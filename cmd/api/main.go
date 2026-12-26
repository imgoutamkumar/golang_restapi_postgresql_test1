package main

import (
	"fmt"
	"log"
	"os"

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
	productService := services.NewProductService(productRepo, redisClient)
	wishlistService := services.NewWishlistService(wishlistRepo, productRepo)

	allocator := repository.NewInventoryAllocationService(db)
	srClient := services.NewShiprocketClient(
		os.Getenv("SHIPROCKET_EMAIL"),
		os.Getenv("SHIPROCKET_PASSWORD"),
	)
	fulfillmentSvc := services.NewFulfillmentService(db, allocator, srClient)

	// 5. Initialize Handlers
	userHandler := handlers.NewUserHandler()
	productHandler := handlers.NewProductHandler(productRepo, productService)
	cartHandler := handlers.NewCartHandler(
		cartRepo,
		productRepo,
		orderRepo,
		redisClient,
		allocator,      // <-- Pass allocator here
		fulfillmentSvc, // <-- Pass fulfillmentSvc here
	)
	wishlistHandler := handlers.NewWishlistHandler(wishlistRepo, wishlistService)

	handlerConfig := routes.HandlerConfig{
		UserHandler:     userHandler, // <-- Prevents nil UserHandler in routes
		ProductHandler:  productHandler,
		CartHandler:     cartHandler,
		WishlistHandler: wishlistHandler,
	}

	// 6. Setup Gin Router
	router := gin.Default()
	router.SetTrustedProxies(nil)
	router.Use(middleware.CORSMiddleware())

	router.GET("/", func(ctx *gin.Context) {
		fmt.Println("Server health check pinged")
		ctx.JSON(200, gin.H{
			"message": "API is up and running successfully",
			"status":  "success",
		})
	})

	// 7. Register All API Routes
	routes.SetRoutes(router, handlerConfig)

	// 8. Start HTTP Server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Server starting on port %s...", port)
	if err := router.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
