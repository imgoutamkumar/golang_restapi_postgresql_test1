package handlers

import (
	"context"
	"log"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

// ProductHandler holds the repository interface for dependency injection.
type ProductHandler struct {
	repo    repository.ProductRepository
	service services.ProductService
}

// NewProductHandler initializes a new ProductHandler.
func NewProductHandler(repo repository.ProductRepository, service services.ProductService) *ProductHandler {
	return &ProductHandler{
		repo:    repo,
		service: service,
	}
}

// ==========================================
// Helper Functions
// ==========================================

// getUserIDFromContext extracts and parses the UUID from the Gin context safely.
func getUserIDFromContext(c *gin.Context) (*uuid.UUID, error) {
	userIdStr, exists := c.Get("userId")
	if !exists || userIdStr == nil {
		return nil, nil // Unauthenticated user (if allowed)
	}

	parsedUserId, err := uuid.Parse(userIdStr.(string))
	if err != nil {
		return nil, err
	}
	return &parsedUserId, nil
}

// ==========================================
// Product Handlers
// ==========================================

func (h *ProductHandler) GetAllProducts(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID format in token", err.Error())
		return
	}

	filters := repository.ProductQueryFilter{
		Page:     c.DefaultQuery("page", "1"),
		Limit:    c.DefaultQuery("limit", "12"),
		Search:   c.Query("searchTerm"),
		Brand:    c.Query("brand"),
		MinPrice: c.Query("minPrice"),
		MaxPrice: c.Query("maxPrice"),
		Discount: c.Query("discount"),
	}

	products, total, err := h.repo.GetAllProducts(c.Request.Context(), userId, filters)
	if err != nil {
		log.Printf("Error fetching products: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch products", nil)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "Data fetched successfully",
		"data":    products,
		"total":   total,
	})
}

func (h *ProductHandler) GetAllProductsForAdmin(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Invalid or missing user ID", err.Error())
		return
	}

	filters := repository.ProductQueryFilter{
		Page:     c.DefaultQuery("page", "1"),
		Limit:    c.DefaultQuery("limit", "12"),
		Search:   c.Query("searchTerm"),
		Brand:    c.Query("brand"),
		MinPrice: c.Query("minPrice"),
		MaxPrice: c.Query("maxPrice"),
		Discount: c.Query("discount"),
	}

	products, total, err := h.repo.GetAllProductsForAdmin(c.Request.Context(), userId, filters)
	if err != nil {
		log.Printf("Error fetching products for admin: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch products", nil)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "Data fetched successfully",
		"data":    products,
		"total":   total,
	})
}

func (h *ProductHandler) GetProductById(c *gin.Context) {
	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID format", err.Error())
		return
	}

	product, err := h.GetProductWithCache(c.Request.Context(), productID)
	if err != nil {
		log.Printf("Error fetching product ID %s: %v", productID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch product", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product fetched successfully", product)
}

func (h *ProductHandler) CreateNewProduct(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.CreateProductRequest
	// Use ShouldBind to support form-data (since you are uploading files)
	if err := c.ShouldBind(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	// TODO: Extract files from the multipart form here.
	// For example, looping through c.MultipartForm().File to populate this map:
	variantFiles := make(map[int][]*multipart.FileHeader)

	// 🚨 Replace the old `services.CreateProductService(...)` with this:
	_, err = h.service.CreateProduct(c.Request.Context(), &req, *userId, variantFiles)

	if err != nil {
		log.Printf("Error creating product: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create product", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Product created successfully", nil)
}

func (h *ProductHandler) UpdateProduct(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", err.Error())
		return
	}

	var product models.Product
	if err := c.ShouldBindJSON(&product); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	ctx := c.Request.Context()
	existingProduct, err := h.repo.GetProductByUUID(ctx, productID)
	if err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Product not found", err.Error())
		return
	}

	if userId.String() != existingProduct.CreatedBy {
		utils.ResponseError(c, http.StatusForbidden, "Not authorized to update this product", nil)
		return
	}

	if err := h.repo.UpdateProduct(ctx, &product); err != nil {
		log.Printf("Error updating product ID %s: %v", productID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Update failed", err.Error())
		return
	}

	// Invalidate Cache
	cacheKey := "product:details:" + product.ID.String()
	if err := config.RDB.Del(ctx, cacheKey).Err(); err != nil {
		log.Printf("Failed to clear cache for key %s: %v", cacheKey, err)
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product updated successfully", product)
}

func (h *ProductHandler) DeleteProduct(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

// GetProductWithCache is now a method of ProductHandler to access the repository.
func (h *ProductHandler) GetProductWithCache(ctx context.Context, productID uuid.UUID) (*dto.ProductResponse, error) {
	product, err := h.repo.GetProductByUUID(ctx, productID)
	if err != nil {
		return nil, err
	}

	response := dto.ProductResponse{
		ID:        product.ID,
		Name:      product.Name,
		ShortDesc: product.ShortDesc,
		Currency:  product.Currency,
		CreatedBy: product.CreatedBy,
		CreatedAt: product.CreatedAt,
		Brand: dto.BrandResponse{
			ID:   product.Brand.ID,
			Name: product.Brand.Name,
		},
		Variants:     product.Variants,
		AttrGroupMap: product.AttrGroupMap,
	}

	return &response, nil
}

func (h *ProductHandler) ProductImagesReorder(c *gin.Context) {
	var req dto.ReorderProductImagesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.ReorderProductImages(c.Request.Context(), req); err != nil {
		log.Printf("Error reordering images: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to reorder product images", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product images reordered successfully", nil)
}

// ==========================================
// Catalog Handlers (Brands, Categories, Attributes)
// ==========================================

func (h *ProductHandler) GetFilters(c *gin.Context) {
	brands, err := h.repo.GetBrands(c.Request.Context())
	if err != nil {
		log.Printf("Error fetching brands for filters: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch filters", nil)
		return
	}

	responses := make([]dto.BrandResponse, 0, len(brands))
	for _, brand := range brands {
		responses = append(responses, dto.BrandResponse{
			ID:   brand.ID.String(),
			Name: brand.Name,
		})
	}

	finalResponses := dto.FiltersResponse{
		Brands: responses,
	}

	utils.ResponseSuccess(c, http.StatusOK, "Filters fetched successfully", finalResponses)
}

func (h *ProductHandler) CreateNewBrand(c *gin.Context) {
	var req dto.CreateBrandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.CreateBrand(c.Request.Context(), req.Name); err != nil {
		log.Printf("Error creating brand: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create brand", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Brand created successfully", nil)
}

func (h *ProductHandler) GetAllBrands(c *gin.Context) {
	brands, err := h.repo.GetBrands(c.Request.Context())
	if err != nil {
		log.Printf("Error fetching brands: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch brands", nil)
		return
	}

	responses := make([]dto.BrandResponse, 0, len(brands))
	for _, brand := range brands {
		responses = append(responses, dto.BrandResponse{
			ID:   brand.ID.String(),
			Name: brand.Name,
		})
	}

	utils.ResponseSuccess(c, http.StatusOK, "Brands fetched successfully", responses)
}

func (h *ProductHandler) CreateNewAttribute(c *gin.Context) {
	var req dto.CreateAttributeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.CreateAttribute(c.Request.Context(), req.Name); err != nil {
		log.Printf("Error creating attribute: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create attribute", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Attribute created successfully", nil)
}

func (h *ProductHandler) GetAllAttributes(c *gin.Context) {
	attributes, err := h.repo.GetAttributeTypes(c.Request.Context())
	if err != nil {
		log.Printf("Error fetching attributes: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attributes", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Attributes fetched successfully", attributes)
}

func (h *ProductHandler) CreateNewAttributeValue(c *gin.Context) {
	attributeId, err := uuid.Parse(c.Param("attributeId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute ID format", err.Error())
		return
	}

	var req dto.CreateAttributeValueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.CreateAttributeValue(c.Request.Context(), req, attributeId); err != nil {
		log.Printf("Error creating attribute value: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create attribute value", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Attribute value created successfully", nil)
}

func (h *ProductHandler) GetAttributeValuesByAttributeId(c *gin.Context) {
	attributeId, err := uuid.Parse(c.Param("attributeId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute ID format", err.Error())
		return
	}

	attributeValues, err := h.repo.GetAttributeValuesByAttributeID(c.Request.Context(), attributeId)
	if err != nil {
		log.Printf("Error fetching attribute values for ID %s: %v", attributeId, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attribute values", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", attributeValues)
}

func (h *ProductHandler) CreateNewCategory(c *gin.Context) {
	var req dto.CreateCategoryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := config.Validate.Struct(req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Validation failed", err.Error())
		return
	}

	if err := h.repo.CreateCategory(c.Request.Context(), req); err != nil {
		log.Printf("Error creating category: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create category", err.Error())
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Category created successfully", nil)
}

func (h *ProductHandler) GetAllCategories(c *gin.Context) {
	categories, err := h.repo.GetAllCategories(c.Request.Context())
	if err != nil {
		log.Printf("Error fetching categories: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch categories", err.Error())
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Categories fetched successfully", categories)
}

// ==========================================
// Unimplemented Handlers (Placeholders)
// ==========================================

func (h *ProductHandler) GetAllAttributeValues(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetAttributeValueById(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetAttributeById(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetNewArrivals(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetBestSellers(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetProductsByCategory(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) GetCategoryById(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) UpdateCategory(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}

func (h *ProductHandler) DeleteCategory(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusNotImplemented, gin.H{"message": "Not implemented yet"})
}
