package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/handlers"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/middleware"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/routes"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

func main() {
	// Root context canceled automatically on Ctrl+C (SIGINT) or container stop (SIGTERM)
	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 1. Load Environment Variables
	env := config.LoadEnv()
	dsn := env.DatabaseUrl
	if dsn == "" {
		log.Fatal("Database URL (DB_URL) is not set in environment variables")
	}

	// 2. Initialize Core Infrastructure
	db, err := config.Connect(dsn)
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}

	utils.RunMigrations()
	config.LoadDefaultRoles()

	redisClient := config.ConnectRedis()
	config.InitializeCloudinary()
	config.InitRazorpay() // Must be initialized before Prepaid Checkout runs

	// 3. Initialize Repositories
	productRepo := repository.NewProductRepository(db)
	cartRepo := repository.NewCartRepository(db)
	orderRepo := repository.NewOrderRepository(db)
	wishlistRepo := repository.NewWishlistRepository(db)

	// 4. Initialize Services
	notifier := services.NewNotificationService(4, 256, nil) // 4 async Gmail SMTP / SMS workers
	authService := services.NewAuthService(notifier)

	productService := services.NewProductService(productRepo, redisClient)
	wishlistService := services.NewWishlistService(wishlistRepo, productRepo)

	allocator := repository.NewInventoryAllocationService(db)
	srClient := services.NewShiprocketClient(
		os.Getenv("SHIPROCKET_EMAIL"),
		os.Getenv("SHIPROCKET_PASSWORD"),
	)
	fulfillmentSvc := services.NewFulfillmentService(db, allocator, srClient)

	// Start background cleanup for expired OTP records (stops cleanly on shutdown)
	startOTPCleanupWorker(rootCtx, 1*time.Hour, 24*time.Hour)

	// 5. Initialize Handlers
	userHandler := handlers.NewUserHandler(authService)
	productHandler := handlers.NewProductHandler(productRepo, productService)
	cartHandler := handlers.NewCartHandler(
		cartRepo,
		productRepo,
		orderRepo,
		redisClient,
		allocator,
		fulfillmentSvc,
	)
	wishlistHandler := handlers.NewWishlistHandler(wishlistRepo, wishlistService, cartRepo, redisClient)
	orderHandler := handlers.NewOrderHandler(db, orderRepo, allocator, fulfillmentSvc)
	platformSvc := services.NewPlatformService(db, notifier, fulfillmentSvc)
platformSvc.StartOutboxWorker(rootCtx, 5*time.Second)

webhookHandler := handlers.NewWebhookHandler(db, orderRepo, allocator, fulfillmentSvc, platformSvc, redisClient)
addressHandler := handlers.NewAddressHandler(db)
adminOpsHandler := handlers.NewAdminOpsHandler(db, platformSvc)
bannerHandler := handlers.NewBannerHandler(db, redisClient)
reviewHandler := handlers.NewReviewHandler(db)
	handlerConfig := routes.HandlerConfig{
		UserHandler:     userHandler,
		ProductHandler:  productHandler,
		CartHandler:     cartHandler,
		WishlistHandler: wishlistHandler,
		OrderHandler:    orderHandler,
		WebhookHandler:  webhookHandler,
		AddressHandler:  addressHandler,
		AdminOpsHandler: adminOpsHandler,
		BannerHandler:   bannerHandler,
		ReviewHandler:   reviewHandler,
	}

	// 6. Setup Gin Router
	router := gin.Default()
	_ = router.SetTrustedProxies(nil)
	router.Use(middleware.CORSMiddleware())

	router.GET("/", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{
			"message": "API is up and running successfully",
			"status":  "success",
		})
	})

	// 7. Register All API Routes
	routes.SetRoutes(router, handlerConfig)

	// 8. Configure Production HTTP Server & Graceful Shutdown
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("Server starting on port %s...", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Background worker: auto-releases reserved stock from unpaid Razorpay orders every 5 minutes
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-rootCtx.Done():
				return
			case <-ticker.C:
				if count, err := allocator.ReleaseExpiredReservations(rootCtx, orderRepo); err == nil && count > 0 {
					log.Printf("[RESERVATION-REAPER] released %d expired unpaid orders", count)
				}
			}
		}
	}()

	// Wait for termination signal
	<-rootCtx.Done()
	log.Println("Shutdown signal received. Draining active requests and OTP queue...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Stop accepting new HTTP requests first, then drain queued Gmail/SMS jobs
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP server forced shutdown: %v", err)
	}
	notifier.Shutdown(shutdownCtx)
	log.Println("Server exited cleanly.")
}

func startOTPCleanupWorker(ctx context.Context, interval, retention time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				deleted, err := repository.CleanupExpiredOTPs(retention)
				if err != nil {
					log.Printf("[OTP-CLEANUP] error purging expired OTPs: %v", err)
				} else if deleted > 0 {
					log.Printf("[OTP-CLEANUP] purged %d expired OTP rows", deleted)
				}
			}
		}
	}()
}
