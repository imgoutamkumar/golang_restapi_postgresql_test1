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
	OrderHandler    *handlers.OrderHandler
	WebhookHandler  *handlers.WebhookHandler
	AddressHandler  *handlers.AddressHandler
	AdminOpsHandler *handlers.AdminOpsHandler
	BannerHandler   *handlers.BannerHandler
	ReviewHandler   *handlers.ReviewHandler
}

// SetRoutes configures all application routes.
func SetRoutes(r *gin.Engine, h HandlerConfig) {

	// PUBLIC PINCODE SERVICEABILITY
	r.GET("/shipping/serviceability", h.OrderHandler.CheckServiceability)

	// ==========================================
	// USER & AUTH ROUTES
	// ==========================================
	users := r.Group("/users")
	{
		// Public auth routes
		users.POST("/register", h.UserHandler.Register)
		users.POST("/login", h.UserHandler.Login)

		// Public Gmail verification OTP routes
		users.POST("/email/verify-otp", h.UserHandler.VerifyEmailOTP)
		users.POST("/email/resend-otp", h.UserHandler.ResendEmailOTP)

		// Public Gmail password reset routes
		users.POST("/password/forgot", h.UserHandler.ForgotPassword)
		users.POST("/password/resend", h.UserHandler.ResendOtpRequest)
		users.POST("/password/reset-otp", h.UserHandler.ResetPasswordWithOTP) // Direct 1-step reset for ForgotPassword.tsx
		users.POST("/password/verify", h.UserHandler.VerifyOtpRequest)        // Legacy 2-step reset_token flow
		users.POST("/password/reset", h.UserHandler.PasswordReset)            // Legacy 2-step reset_token flow

		// Protected user routes
		protectedUsers := users.Group("")
		protectedUsers.Use(middleware.AuthMiddleware())
		{
			// Mobile OTP verification (requires logged-in user)
			protectedUsers.POST("/phone/send-otp", h.UserHandler.SendPhoneOTP)
			protectedUsers.POST("/phone/verify-otp", h.UserHandler.VerifyPhoneOTP)

			// User profile & queries (keep static routes before /:id)
			protectedUsers.GET("/all", h.UserHandler.GetAllUsers)
			protectedUsers.GET("/search", h.UserHandler.GetFilterAndSearchUsers)
			protectedUsers.GET("/userprofile", h.UserHandler.GetUserProfile)
			protectedUsers.GET("/user", h.UserHandler.GetUserByEmail)
			protectedUsers.GET("/:id", h.UserHandler.GetUser)
		}
	}

	// ==========================================
	// PRODUCT & CATALOG ROUTES
	// ==========================================
	products := r.Group("/products")
	{
		// Public Storefront Routes
		products.GET("/all", h.ProductHandler.GetAllProducts)
		products.GET("/filters", h.ProductHandler.GetFilters)
		products.GET("/new-arrivals", h.ProductHandler.GetNewArrivals)
		products.GET("/best-sellers", h.ProductHandler.GetBestSellers)
		products.GET("/category/:categoryId", h.ProductHandler.GetProductsByCategory)
		products.GET("/brand/all", h.ProductHandler.GetAllBrands)
		products.GET("/category/all", h.ProductHandler.GetAllCategories)
		products.GET("/attribute/all", h.ProductHandler.GetAllAttributes)
		products.GET("/attribute-value/all", h.ProductHandler.GetAllAttributeValues)
		products.GET("/attribute-value/:attributeId", h.ProductHandler.GetAttributeValuesByAttributeId)

		// Admin-Only Catalog & Inventory Routes (keep before /:id)
		adminProducts := products.Group("")
		adminProducts.Use(middleware.AuthMiddleware(), middleware.IsAuthorized("Admin"))
		{
			adminProducts.GET("/allProducts", h.ProductHandler.GetAllProductsForAdmin)
			adminProducts.GET("/low-stock", h.ProductHandler.GetLowStockVariants)

			adminProducts.POST("/create", h.ProductHandler.CreateNewProduct)
			adminProducts.PUT("/:id", h.ProductHandler.UpdateProduct)
			adminProducts.PATCH("/:id/status", h.ProductHandler.UpdateProductStatus)
			adminProducts.DELETE("/:id", h.ProductHandler.DeleteProduct)

			// Variants & Media
			adminProducts.POST("/:id/variants", h.ProductHandler.AddVariant)
			adminProducts.PUT("/variants/:variantId", h.ProductHandler.UpdateVariant)
			adminProducts.PATCH("/variants/:variantId/stock", h.ProductHandler.AdjustVariantStock)
			adminProducts.DELETE("/variants/:variantId", h.ProductHandler.DeleteVariant)
			adminProducts.PATCH("/reorder-images", h.ProductHandler.ProductImagesReorder)
			adminProducts.DELETE("/images/:imageId", h.ProductHandler.DeleteProductImage)

			// Brands CRUD
			adminProducts.POST("/brand/create", h.ProductHandler.CreateNewBrand)
			adminProducts.PUT("/brand/:id", h.ProductHandler.UpdateBrand)
			adminProducts.DELETE("/brand/:id", h.ProductHandler.DeleteBrand)

			// Categories CRUD
			adminProducts.POST("/category/create", h.ProductHandler.CreateNewCategory)
			adminProducts.GET("/category/detail/:id", h.ProductHandler.GetCategoryById)
			adminProducts.PUT("/category/:id", h.ProductHandler.UpdateCategory)
			adminProducts.DELETE("/category/:id", h.ProductHandler.DeleteCategory)

			// Attributes CRUD
			adminProducts.POST("/attribute/create", h.ProductHandler.CreateNewAttribute)
			adminProducts.GET("/attribute/detail/:id", h.ProductHandler.GetAttributeById)
			adminProducts.POST("/attribute/value/create/:attributeId", h.ProductHandler.CreateNewAttributeValue)
			adminProducts.GET("/attribute/value/detail/:id", h.ProductHandler.GetAttributeValueById)
		}

		// Public Dynamic Product Routes (kept last to avoid capturing static paths)
		products.GET("/:id/related", h.ProductHandler.GetRelatedProducts)
		products.GET("/:id", h.ProductHandler.GetProductById)
	}

	// ==========================================
	// CART ROUTES
	// ==========================================
	cart := r.Group("/cart")
	{
		userCart := cart.Group("")
		userCart.Use(middleware.AuthMiddleware())
		{
			userCart.GET("/items", h.CartHandler.GetAllCartItems)
			userCart.POST("/item", h.CartHandler.AddOrUpdateCartItem)
			userCart.PATCH("/item/:variantId", h.CartHandler.UpdateCartItemQuantity)
			userCart.DELETE("/item/:variantId", h.CartHandler.RemoveCartItemFromCart)
			userCart.DELETE("/clear", h.CartHandler.ClearCart)
			userCart.POST("/validate-coupon", h.CartHandler.ValidateCoupon)
			userCart.POST("/checkout", h.CartHandler.Checkout)
			userCart.POST("/verify-payment", h.CartHandler.VerifyPayment)
		}

		adminCart := cart.Group("")
		adminCart.Use(middleware.AuthMiddleware(), middleware.IsAuthorized("Admin"))
		{
			adminCart.GET("/:userId", h.CartHandler.GetCart)
			adminCart.DELETE("/:userId", h.CartHandler.DeleteCart)
		}
	}

	// ==========================================
	// WISHLIST ROUTES
	// ==========================================
	wishlist := r.Group("/wishlist")
	wishlist.Use(middleware.AuthMiddleware())
	{
		wishlist.GET("", h.WishlistHandler.GetWishlist)
		wishlist.POST("/add", h.WishlistHandler.AddItemToWishlist)
		wishlist.POST("/toggle", h.WishlistHandler.ToggleWishlistItem)
		wishlist.POST("/move-to-cart", h.WishlistHandler.MoveWishlistItemToCart)
		wishlist.DELETE("/remove", h.WishlistHandler.RemoveItemFromWishlist)
		wishlist.DELETE("/:variantId", h.WishlistHandler.RemoveItemFromWishlist)
	}

	// USER & ADMIN ORDERS + RETURNS
	orders := r.Group("/orders")
	orders.Use(middleware.AuthMiddleware())
	{
		orders.GET("/my", h.OrderHandler.GetMyOrders)
		orders.GET("/:id", h.OrderHandler.GetOrderDetails)
		orders.POST("/:id/cancel", h.OrderHandler.CancelOrder)
		orders.POST("/returns", h.OrderHandler.RequestReturn)

		adminOrders := orders.Group("/admin")
		adminOrders.Use(middleware.IsAuthorized("Admin"))
		{
			adminOrders.GET("/all", h.OrderHandler.GetAllOrdersForAdmin)
			adminOrders.POST("/:id/dispatch", h.OrderHandler.PackAndSchedulePickup)
			adminOrders.POST("/shipments/:shipmentId/sync", h.OrderHandler.SyncShipmentTracking)
			adminOrders.POST("/returns/:id/approve", h.OrderHandler.ApproveReturnAndSchedulePickup)
			adminOrders.GET("/returns", h.OrderHandler.AdminListReturns)
			adminOrders.PATCH("/returns/:id/status", h.OrderHandler.AdminUpdateReturnStatus)
		}
	}

	// 3RD-PARTY WEBHOOKS (No JWT AuthMiddleware — verified via secret headers inside handlers)
	webhooks := r.Group("/webhooks")
	{
		webhooks.POST("/shiprocket", h.WebhookHandler.HandleShiprocketWebhook)
		webhooks.POST("/razorpay", h.WebhookHandler.HandleRazorpayWebhook)
	}

	// Apply IdempotencyMiddleware on sensitive money-moving POST routes:
	// userCart.POST("/checkout", middleware.IdempotencyMiddleware(db), h.CartHandler.Checkout)

	// USER ADDRESSES
	addresses := r.Group("/addresses")
	addresses.Use(middleware.AuthMiddleware())
	{
		addresses.GET("", h.AddressHandler.ListMyAddresses)
		addresses.POST("", h.AddressHandler.CreateAddress)
		addresses.PUT("/:id", h.AddressHandler.UpdateAddress)
		addresses.PATCH("/:id/default", h.AddressHandler.SetDefaultAddress)
		addresses.DELETE("/:id", h.AddressHandler.DeleteAddress)
	}

	// USER COUPONS, INVOICES & IN-APP NOTIFICATIONS
	r.GET("/coupons/active", h.AdminOpsHandler.ListActiveCoupons)
	r.GET("/orders/:id/invoice", middleware.AuthMiddleware(), h.AdminOpsHandler.GetOrderInvoice)

	notifs := r.Group("/notifications", middleware.AuthMiddleware())
	{
		notifs.GET("", h.AdminOpsHandler.GetMyNotifications)
		notifs.PATCH("/read-all", h.AdminOpsHandler.MarkNotificationsRead)
		notifs.PATCH("/:id/read", h.AdminOpsHandler.MarkNotificationsRead)
	}

	// In internal/routes/routes.go (add BannerHandler & ReviewHandler to HandlerConfig):
	// PUBLIC BANNERS & REVIEWS
	r.GET("/banners", h.BannerHandler.GetActiveBanners)
	r.GET("/reviews/product/:productId", h.ReviewHandler.GetProductReviews)

	// USER REVIEWS
	reviews := r.Group("/reviews", middleware.AuthMiddleware())
	{
		reviews.GET("/my", h.ReviewHandler.GetMyReviews)
		reviews.POST("", h.ReviewHandler.SubmitReview)
		reviews.DELETE("/:id", h.ReviewHandler.DeleteReview)
	}

	// ADMIN OPERATIONS (COUPONS, WAREHOUSES, STOCK TRANSFERS, SETTINGS, WEBHOOKS, AUDIT LOGS)
	adminOps := r.Group("/admin")
	adminOps.Use(middleware.AuthMiddleware(), middleware.IsAuthorized("Admin"))
	{
		adminOps.GET("/coupons", h.AdminOpsHandler.AdminListCoupons)
		adminOps.POST("/coupons", h.AdminOpsHandler.AdminCreateCoupon)
		adminOps.PATCH("/coupons/:id/toggle", h.AdminOpsHandler.AdminToggleCoupon)
		adminOps.DELETE("/coupons/:id", h.AdminOpsHandler.AdminDeleteCoupon)

		adminOps.GET("/warehouses", h.AdminOpsHandler.AdminListWarehouses)
		adminOps.POST("/stock-transfers", h.AdminOpsHandler.AdminCreateStockTransfer)
		adminOps.POST("/stock-transfers/:id/dispatch", h.AdminOpsHandler.AdminDispatchStockTransfer)
		adminOps.POST("/stock-transfers/:id/receive", h.AdminOpsHandler.AdminReceiveStockTransfer)

		adminOps.GET("/settings", h.AdminOpsHandler.AdminGetAppConfigs)
		adminOps.PUT("/settings", h.AdminOpsHandler.AdminUpsertAppConfig)

		adminOps.GET("/webhooks", h.WebhookHandler.ListWebhookEvents)
		adminOps.POST("/webhooks/:id/retry", h.WebhookHandler.RetryWebhookEvent)
		adminOps.GET("/audit-logs", h.AdminOpsHandler.AdminListAuditLogs)

		adminOps.GET("/banners", h.BannerHandler.AdminListBanners)
		adminOps.POST("/banners", h.BannerHandler.CreateBanner)
		adminOps.PUT("/banners/:id", h.BannerHandler.UpdateBanner)
		adminOps.PATCH("/banners/:id/toggle", h.BannerHandler.ToggleBannerActive)
		adminOps.POST("/banners/:id/images", h.BannerHandler.AddBannerImage)
		adminOps.PATCH("/banners/:id/images/reorder", h.BannerHandler.ReorderBannerImages)
		adminOps.DELETE("/banners/images/:imageId", h.BannerHandler.DeleteBannerImage)
		adminOps.DELETE("/banners/:id", h.BannerHandler.DeleteBanner)
		adminOps.GET("/reviews", h.ReviewHandler.AdminListReviews)
		adminOps.GET("/customers", h.AdminOpsHandler.AdminListCustomers)
		adminOps.PATCH("/customers/:id/toggle-block", h.AdminOpsHandler.AdminToggleCustomerBlock)
		adminOps.POST("/warehouses", h.AdminOpsHandler.AdminCreateWarehouse)
		adminOps.PATCH("/warehouses/:id/toggle", h.AdminOpsHandler.AdminToggleWarehouse)
		adminOps.GET("/support/tickets", h.AdminOpsHandler.AdminListSupportTickets)
		adminOps.POST("/support/tickets/:id/reply", h.AdminOpsHandler.AdminReplySupportTicket)
		adminOps.PATCH("/support/tickets/:id/resolve", h.AdminOpsHandler.AdminResolveSupportTicket)

	}

}
