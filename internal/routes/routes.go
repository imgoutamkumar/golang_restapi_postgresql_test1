package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/handlers"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/middleware"
)

// HandlerConfig holds all the instantiated handlers.
// This prevents the use of global state and makes the router easily testable.
type HandlerConfig struct {
	UserHandler     *handlers.UserHandler
	ProductHandler  *handlers.ProductHandler
	CartHandler     *handlers.CartHandler
	WishlistHandler *handlers.WishlistHandler
}

// SetRoutes configures all application routes.
func SetRoutes(r *gin.Engine, h HandlerConfig) {

	// ==========================================
	// USER ROUTES
	// ==========================================
	users := r.Group("/users")
	{
		// Public routes
		users.POST("/register", h.UserHandler.Register)
		users.POST("/login", h.UserHandler.Login)
		users.POST("/password/forgot", h.UserHandler.SendOtpRequest)
		users.POST("/password/resend", h.UserHandler.ResendOtpRequest)
		users.POST("/password/verify", h.UserHandler.VerifyOtpRequest)
		users.POST("/password/reset", h.UserHandler.PasswordReset)

		// Protected routes
		protectedUsers := users.Group("")
		protectedUsers.Use(middleware.AuthMiddleware())
		{
			protectedUsers.GET("/all", h.UserHandler.GetAllUsers)
			protectedUsers.GET("/search", h.UserHandler.GetFilterAndSearchUsers)
			protectedUsers.GET("/userprofile", h.UserHandler.GetUserProfile)
			protectedUsers.GET("/user", h.UserHandler.GetUserByEmail)
			protectedUsers.GET("/:id", h.UserHandler.GetUser)
		}
	}

	// ==========================================
	// PRODUCT ROUTES
	// ==========================================
	products := r.Group("/products")
	{
		// Public routes
		products.GET("/all", h.ProductHandler.GetAllProducts)
		products.GET("/filters", h.ProductHandler.GetFilters)

		// Protected routes
		protectedProducts := products.Group("")
		protectedProducts.Use(middleware.AuthMiddleware())
		{
			// Fixed Bug: Changed `product.GET` to `protectedProducts.GET` to enforce Auth
			protectedProducts.GET("/allProducts", h.ProductHandler.GetAllProductsForAdmin)
			protectedProducts.GET("/:id", h.ProductHandler.GetProductById)
			protectedProducts.POST("/create", h.ProductHandler.CreateNewProduct)
			protectedProducts.PUT("/:id", h.ProductHandler.UpdateProduct)
			protectedProducts.DELETE("/:id", h.ProductHandler.DeleteProduct)
			protectedProducts.PATCH("/reorder-images", h.ProductHandler.ProductImagesReorder)

			// Catalog Data (Brands, Categories, Attributes)
			protectedProducts.POST("/brand/create", h.ProductHandler.CreateNewBrand)
			protectedProducts.GET("/brand/all", h.ProductHandler.GetAllBrands)

			protectedProducts.POST("/category/create", h.ProductHandler.CreateNewCategory)
			protectedProducts.GET("/category/all", h.ProductHandler.GetAllCategories)

			protectedProducts.GET("/attribute/all", h.ProductHandler.GetAllAttributes)
			protectedProducts.POST("/attribute/create", h.ProductHandler.CreateNewAttribute)

			protectedProducts.GET("/attribute-value/:attributeId", h.ProductHandler.GetAttributeValuesByAttributeId)
			protectedProducts.POST("/attribute/value/create/:attributeId", h.ProductHandler.CreateNewAttributeValue)
		}
	}

	// ==========================================
	// CART ROUTES
	// ==========================================
	cart := r.Group("/cart")
	{
		// Standard User Cart Routes
		userCart := cart.Group("")
		userCart.Use(middleware.AuthMiddleware())
		{
			userCart.GET("/items", h.CartHandler.GetAllCartItems)
			userCart.POST("/item", h.CartHandler.AddOrUpdateCartItem)
			userCart.POST("/checkout", h.CartHandler.Checkout)
			userCart.POST("/verify-payment", h.CartHandler.VerifyPayment)
		}

		// Admin Cart Routes
		adminCart := cart.Group("")
		adminCart.Use(middleware.AuthMiddleware(), middleware.IsAuthorized("Admin"))
		{
			adminCart.GET("/:userId", h.CartHandler.GetCart)
			adminCart.DELETE("/:userId", h.CartHandler.DeleteCart)
		}
	}
}
