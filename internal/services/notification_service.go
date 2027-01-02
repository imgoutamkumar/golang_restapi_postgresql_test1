package services

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"time"
)

type EmailJob struct {
	To      string
	Subject string
	HTML    string
}

type SMSJob struct {
	Phone   string
	Message string
}

// SMSSender lets you plug in MSG91, Fast2SMS, or Twilio later without touching AuthService.
type SMSSender interface {
	SendSMS(phone, message string) error
}

// DevLogSMSSender logs SMS OTPs safely during development until a paid Indian SMS gateway is wired.
type DevLogSMSSender struct{}

func (DevLogSMSSender) SendSMS(phone, message string) error {
	log.Printf("[SMS-DEV] To=%s | %s", phone, message)
	return nil
}

type GmailConfig struct {
	Host     string
	Port     string
	Username string
	Password string // Gmail 16-character App Password
	FromName string
}

type NotificationService struct {
	gmail     GmailConfig
	smsSender SMSSender
	emailCh   chan EmailJob
	smsCh     chan SMSJob
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func NewNotificationService(workers int, queueSize int, sms SMSSender) *NotificationService {
	if workers < 1 {
		workers = 4
	}
	if queueSize < 32 {
		queueSize = 256
	}
	if sms == nil {
		sms = DevLogSMSSender{}
	}

	host := os.Getenv("SMTP_HOST")
	if host == "" {
		host = "smtp.gmail.com"
	}
	port := os.Getenv("SMTP_PORT")
	if port == "" {
		port = "587"
	}
	fromName := os.Getenv("SMTP_FROM_NAME")
	if fromName == "" {
		fromName = "PikaPika Atelier"
	}

	svc := &NotificationService{
		gmail: GmailConfig{
			Host:     host,
			Port:     port,
			Username: strings.TrimSpace(os.Getenv("SMTP_EMAIL")),
			Password: strings.TrimSpace(os.Getenv("SMTP_APP_PASSWORD")),
			FromName: fromName,
		},
		smsSender: sms,
		emailCh:   make(chan EmailJob, queueSize),
		smsCh:     make(chan SMSJob, queueSize),
	}

	for i := 0; i < workers; i++ {
		svc.wg.Add(2)
		go svc.emailWorker()
		go svc.smsWorker()
	}

	return svc
}

// EnqueueEmail pushes an email job without blocking the HTTP request.
func (s *NotificationService) EnqueueEmail(job EmailJob) bool {
	select {
	case s.emailCh <- job:
		return true
	default:
		log.Printf("[MAILER] email queue full, dropping message to %s", job.To)
		return false
	}
}

// EnqueueSMS pushes an SMS job without blocking the HTTP request.
func (s *NotificationService) EnqueueSMS(job SMSJob) bool {
	select {
	case s.smsCh <- job:
		return true
	default:
		log.Printf("[SMS] sms queue full, dropping message to %s", job.Phone)
		return false
	}
}

// Shutdown drains pending jobs gracefully when your server stops.
func (s *NotificationService) Shutdown(ctx context.Context) {
	s.closeOnce.Do(func() {
		close(s.emailCh)
		close(s.smsCh)
	})

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		log.Println("[NOTIFICATION] shutdown timed out before draining all jobs")
	}
}

func (s *NotificationService) emailWorker() {
	defer s.wg.Done()
	for job := range s.emailCh {
		var err error
		for attempt := 1; attempt <= 3; attempt++ {
			err = s.sendGmailSMTP(job)
			if err == nil {
				break
			}
			time.Sleep(time.Duration(attempt) * 700 * time.Millisecond)
		}
		if err != nil {
			log.Printf("[MAILER] failed to send email to %s: %v", job.To, err)
		}
	}
}

func (s *NotificationService) smsWorker() {
	defer s.wg.Done()
	for job := range s.smsCh {
		if err := s.smsSender.SendSMS(job.Phone, job.Message); err != nil {
			log.Printf("[SMS] failed to send SMS to %s: %v", job.Phone, err)
		}
	}
}

func (s *NotificationService) sendGmailSMTP(job EmailJob) error {

	if strings.TrimSpace(os.Getenv("BREVO_API_KEY")) != "" {
		return sendEmailViaBrevo(job)
	}
	// Otherwise keep your existing SMTP / [MAILER-DEV] fallback for local testing

	// Safe fallback if SMTP env vars aren't configured locally yet
	if s.gmail.Username == "" || s.gmail.Password == "" {
		log.Printf("[MAILER-DEV] SMTP_EMAIL not set. To=%s | Subject=%s", job.To, job.Subject)
		return nil
	}

	addr := fmt.Sprintf("%s:%s", s.gmail.Host, s.gmail.Port)
	headers := strings.Join([]string{
		fmt.Sprintf("From: %s <%s>", s.gmail.FromName, s.gmail.Username),
		fmt.Sprintf("To: %s", job.To),
		fmt.Sprintf("Subject: %s", job.Subject),
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=\"UTF-8\"",
		"",
		job.HTML,
	}, "\r\n")

	client, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer client.Close()

	tlsCfg := &tls.Config{ServerName: s.gmail.Host, MinVersion: tls.VersionTLS12}
	if err := client.StartTLS(tlsCfg); err != nil {
		return err
	}

	auth := smtp.PlainAuth("", s.gmail.Username, s.gmail.Password, s.gmail.Host)
	if err := client.Auth(auth); err != nil {
		return err
	}
	if err := client.Mail(s.gmail.Username); err != nil {
		return err
	}
	if err := client.Rcpt(job.To); err != nil {
		return err
	}

	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(headers)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func sendEmailViaBrevo(job EmailJob) error {
	apiKey := strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	fromEmail := strings.TrimSpace(os.Getenv("MAIL_FROM_EMAIL"))
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(os.Getenv("SMTP_EMAIL"))
	}
	if fromEmail == "" {
		return fmt.Errorf("brevo mailer error: MAIL_FROM_EMAIL (or SMTP_EMAIL) is not set")
	}

	fromName := strings.TrimSpace(os.Getenv("MAIL_FROM_NAME"))
	if fromName == "" {
		fromName = strings.TrimSpace(os.Getenv("SMTP_FROM_NAME"))
	}
	if fromName == "" {
		fromName = "PikaPika Atelier"
	}

	payload := map[string]any{
		"sender": map[string]string{
			"name":  fromName,
			"email": fromEmail,
		},
		"to": []map[string]string{
			{"email": job.To},
		},
		"subject":     job.Subject,
		"htmlContent": job.HTML,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("brevo status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	log.Printf("[MAILER-BREVO] Sent email to=%s | subject=%q", job.To, job.Subject)
	return nil
}

// BuildOTPEmailHTML generates a clean branded email matching your PikaPika dusty-rose theme.
func BuildOTPEmailHTML(heading, intro, otp string, expiryMinutes int) string {
	return fmt.Sprintf(`<!doctype html>
<html>
<body style="margin:0;padding:24px;background:#F7D9E4;font-family:Segoe UI,Arial,sans-serif;color:#3E2329;">
  <div style="max-width:460px;margin:0 auto;background:#FFF6F9;border:1px solid #E6B2C3;border-radius:20px;overflow:hidden;">
    <div style="background:linear-gradient(90deg,#461D2C,#A63A5D,#D96B8F);padding:20px 24px;color:#FFF6F9;">
      <div style="font-size:22px;font-weight:700;letter-spacing:0.5px;">PikaPika Atelier</div>
      <div style="font-size:12px;opacity:0.9;margin-top:4px;">%s</div>
    </div>
    <div style="padding:24px;">
      <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#5C3942;">%s</p>
      <div style="text-align:center;background:#FAE8EF;border:1px dashed #C8557A;border-radius:14px;padding:16px;margin:18px 0;">
        <div style="font-size:11px;font-weight:700;letter-spacing:1.5px;text-transform:uppercase;color:#9E385A;">Your 6-Digit Verification Code</div>
        <div style="font-size:32px;font-weight:800;letter-spacing:8px;color:#3E2329;margin-top:6px;">%s</div>
      </div>
      <p style="margin:0;font-size:12px;color:#754E59;">This code expires in <strong>%d minutes</strong>. Never share it with anyone.</p>
    </div>
  </div>
</body>
</html>`, heading, intro, otp, expiryMinutes)
}
