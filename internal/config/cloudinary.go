package config

import (
	"log"
	"strings"

	"github.com/cloudinary/cloudinary-go/v2"
)

var CLD *cloudinary.Cloudinary

func InitializeCloudinary() {
	env := LoadEnv()

	cloudName := strings.TrimSpace(env.CLOUDINARTY_CLOUD_NAME)
	apiKey := strings.TrimSpace(env.CLOUDINARTY_API_KEY)
	apiSecret := strings.TrimSpace(env.CLOUDINARTY_API_SECRET)

	if cloudName == "" || apiKey == "" || apiSecret == "" {
		log.Fatal("Cloudinary init failed: missing cloud name, API key, or API secret in environment")
	}

	// NewFromParams avoids URL-encoding issues if the API secret contains special characters
	var err error
	CLD, err = cloudinary.NewFromParams(cloudName, apiKey, apiSecret)
	if err != nil {
		log.Fatal("Cloudinary init failed:", err)
	}
}
