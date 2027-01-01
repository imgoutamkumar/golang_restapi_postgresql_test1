package handlers

import (
	"encoding/json"
	"errors"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/repository"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/services"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/utils"
)

type ProductHandler struct {
	repo    repository.ProductRepository
	service services.ProductService
}

func NewProductHandler(repo repository.ProductRepository, service services.ProductService) *ProductHandler {
	return &ProductHandler{
		repo:    repo,
		service: service,
	}
}

// ==========================================
// Context & Multipart Helpers
// ==========================================

func getUserIDFromContext(c *gin.Context) (*uuid.UUID, error) {
	userIdVal, exists := c.Get("userId")
	if !exists || userIdVal == nil {
		return nil, nil
	}
	str, ok := userIdVal.(string)
	if !ok || str == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(str)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func isAdminFromContext(c *gin.Context) bool {
	roleVal, exists := c.Get("role")
	if !exists || roleVal == nil {
		return false
	}
	roleStr, ok := roleVal.(string)
	return ok && strings.EqualFold(roleStr, "admin")
}

// extractVariantFiles parses multipart keys like "variant_images_0", "variant_images_1" from NewProduct.tsx.
func extractVariantFiles(c *gin.Context) map[int][]*multipart.FileHeader {
	variantFiles := make(map[int][]*multipart.FileHeader)
	form, err := c.MultipartForm()
	if err != nil || form == nil {
		return variantFiles
	}

	const prefix = "variant_images_"
	for key, files := range form.File {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimPrefix(key, prefix))
		if err != nil || idx < 0 {
			continue
		}
		variantFiles[idx] = append(variantFiles[idx], files...)
	}
	return variantFiles
}

func parseProductQueryFilter(c *gin.Context) repository.ProductQueryFilter {
	search := strings.TrimSpace(c.Query("q"))
	if search == "" {
		search = strings.TrimSpace(c.Query("searchTerm"))
	}
	return repository.ProductQueryFilter{
		Page:       c.DefaultQuery("page", "1"),
		Limit:      c.DefaultQuery("limit", "12"),
		Search:     search,
		Brand:      c.Query("brand"),
		CategoryID: c.Query("category"),
		Status:     c.Query("status"),
		MinPrice:   c.Query("minPrice"),
		MaxPrice:   c.Query("maxPrice"),
		Discount:   c.Query("discount"),
		Sort:       c.Query("sort"),
		InStock:    c.Query("inStock"),
	}
}

// ==========================================
// STOREFRONT (USER-SIDE) HANDLERS
// ==========================================

func (h *ProductHandler) GetAllProducts(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid user ID format in token", err.Error())
		return
	}

	filters := parseProductQueryFilter(c)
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

func (h *ProductHandler) GetProductById(c *gin.Context) {
	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID format", nil)
		return
	}

	userId, _ := getUserIDFromContext(c)
	product, err := h.service.GetProductByID(c.Request.Context(), productID, userId)
	if err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
			return
		}
		log.Printf("Error fetching product %s: %v", productID, err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch product", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product fetched successfully", product)
}

func (h *ProductHandler) GetProductsByCategory(c *gin.Context) {
	categoryID := c.Param("categoryId")
	if _, err := uuid.Parse(categoryID); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid category ID format", nil)
		return
	}

	userId, _ := getUserIDFromContext(c)
	filters := parseProductQueryFilter(c)
	filters.CategoryID = categoryID

	products, total, err := h.repo.GetAllProducts(c.Request.Context(), userId, filters)
	if err != nil {
		log.Printf("Error fetching category products: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch category products", nil)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "Category products fetched successfully",
		"data":    products,
		"total":   total,
	})
}

func (h *ProductHandler) GetNewArrivals(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "12"))
	products, err := h.service.GetNewArrivals(c.Request.Context(), limit)
	if err != nil {
		log.Printf("Error fetching new arrivals: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch new arrivals", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "New arrivals fetched successfully", products)
}

func (h *ProductHandler) GetBestSellers(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "12"))
	products, err := h.service.GetBestSellers(c.Request.Context(), limit)
	if err != nil {
		log.Printf("Error fetching best sellers: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch best sellers", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Best sellers fetched successfully", products)
}

func (h *ProductHandler) GetRelatedProducts(c *gin.Context) {
	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID format", nil)
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))

	products, err := h.repo.GetRelatedProducts(c.Request.Context(), productID, limit)
	if err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch related products", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Related products fetched successfully", products)
}

func (h *ProductHandler) GetFilters(c *gin.Context) {
	filters, err := h.service.GetFilters(c.Request.Context())
	if err != nil {
		log.Printf("Error fetching filters: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch filters", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Filters fetched successfully", filters)
}

// ==========================================
// ADMIN PRODUCT & INVENTORY HANDLERS
// ==========================================

func (h *ProductHandler) GetAllProductsForAdmin(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	filters := parseProductQueryFilter(c)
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

func (h *ProductHandler) CreateNewProduct(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	var req dto.CreateProductRequest
	if err := c.ShouldBind(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	variantFiles := extractVariantFiles(c)
	created, err := h.service.CreateProduct(c.Request.Context(), &req, *userId, variantFiles)
	if err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		log.Printf("Error creating product: %v", err)
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Product created successfully", created)
}

func (h *ProductHandler) UpdateProduct(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", nil)
		return
	}

	var req dto.UpdateProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	updated, err := h.service.UpdateProduct(c.Request.Context(), productID, *userId, isAdminFromContext(c), &req)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrProductNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
		case errors.Is(err, services.ErrForbiddenAction):
			utils.ResponseError(c, http.StatusForbidden, "Not authorized to update this product", nil)
		default:
			log.Printf("Error updating product %s: %v", productID, err)
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update product", nil)
		}
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product updated successfully", updated)
}

func (h *ProductHandler) UpdateProductStatus(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", nil)
		return
	}

	var req dto.UpdateProductStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Valid status is required", err.Error())
		return
	}

	if err := h.service.UpdateProductStatus(c.Request.Context(), productID, *userId, isAdminFromContext(c), req.Status); err != nil {
		switch {
		case errors.Is(err, repository.ErrProductNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
		case errors.Is(err, services.ErrForbiddenAction):
			utils.ResponseError(c, http.StatusForbidden, "Not authorized", nil)
		default:
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to update product status", nil)
		}
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product status updated", gin.H{"status": req.Status})
}

func (h *ProductHandler) DeleteProduct(c *gin.Context) {
	userId, err := getUserIDFromContext(c)
	if err != nil || userId == nil {
		utils.ResponseError(c, http.StatusUnauthorized, "Unauthorized", nil)
		return
	}

	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", nil)
		return
	}

	if err := h.service.DeleteProduct(c.Request.Context(), productID, *userId, isAdminFromContext(c)); err != nil {
		switch {
		case errors.Is(err, repository.ErrProductNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
		case errors.Is(err, services.ErrForbiddenAction):
			utils.ResponseError(c, http.StatusForbidden, "Not authorized to delete this product", nil)
		default:
			log.Printf("Error deleting product %s: %v", productID, err)
			utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete product", nil)
		}
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product deleted successfully", nil)
}

// ==========================================
// VARIANTS, STOCK & MEDIA HANDLERS
// ==========================================

func (h *ProductHandler) AddVariant(c *gin.Context) {
	productID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid product ID", nil)
		return
	}

	var input dto.CreateVariantInput
	rawJSON := c.PostForm("variant")
	if rawJSON != "" {
		if err := json.Unmarshal([]byte(rawJSON), &input); err != nil {
			utils.ResponseError(c, http.StatusBadRequest, "Invalid variant JSON", err.Error())
			return
		}
	} else if err := c.ShouldBindJSON(&input); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant payload", err.Error())
		return
	}

	var files []*multipart.FileHeader
	if form, err := c.MultipartForm(); err == nil && form != nil {
		files = form.File["images"]
	}

	variant, err := h.service.AddVariant(c.Request.Context(), productID, input, files)
	if err != nil {
		if errors.Is(err, repository.ErrProductNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Product not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Variant added successfully", variant)
}

func (h *ProductHandler) UpdateVariant(c *gin.Context) {
	variantID, err := uuid.Parse(c.Param("variantId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
		return
	}

	var req dto.UpdateVariantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant update payload", err.Error())
		return
	}

	if err := h.service.UpdateVariant(c.Request.Context(), variantID, &req); err != nil {
		if errors.Is(err, repository.ErrVariantNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Variant not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update variant", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Variant updated successfully", nil)
}

func (h *ProductHandler) DeleteVariant(c *gin.Context) {
	variantID, err := uuid.Parse(c.Param("variantId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
		return
	}

	if err := h.service.DeleteVariant(c.Request.Context(), variantID); err != nil {
		if errors.Is(err, repository.ErrVariantNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Variant not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to delete variant", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Variant deleted successfully", nil)
}

func (h *ProductHandler) AdjustVariantStock(c *gin.Context) {
	variantID, err := uuid.Parse(c.Param("variantId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid variant ID", nil)
		return
	}

	var req dto.AdjustStockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid stock payload", err.Error())
		return
	}

	nextStock, err := h.service.AdjustVariantStock(c.Request.Context(), variantID, &req)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrVariantNotFound):
			utils.ResponseError(c, http.StatusNotFound, "Variant not found", nil)
		case errors.Is(err, repository.ErrInsufficientStock):
			utils.ResponseError(c, http.StatusBadRequest, "Stock cannot drop below zero", nil)
		default:
			utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		}
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Variant stock updated", gin.H{
		"variant_id": variantID.String(),
		"stock":      nextStock,
	})
}

func (h *ProductHandler) GetLowStockVariants(c *gin.Context) {
	threshold, _ := strconv.Atoi(c.DefaultQuery("threshold", "5"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "25"))

	items, err := h.repo.GetLowStockVariants(c.Request.Context(), threshold, limit)
	if err != nil {
		log.Printf("Error fetching low stock SKUs: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch low stock SKUs", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Low stock SKUs fetched successfully", items)
}

func (h *ProductHandler) ProductImagesReorder(c *gin.Context) {
	var req dto.ReorderProductImagesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.service.ReorderImages(c.Request.Context(), req); err != nil {
		log.Printf("Error reordering images: %v", err)
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to reorder product images", nil)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Product images reordered successfully", nil)
}

func (h *ProductHandler) DeleteProductImage(c *gin.Context) {
	imageID, err := uuid.Parse(c.Param("imageId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid image ID", nil)
		return
	}

	if err := h.service.DeleteImage(c.Request.Context(), imageID); err != nil {
		utils.ResponseError(c, http.StatusNotFound, "Image not found", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Image deleted successfully", nil)
}

// ==========================================
// BRANDS, CATEGORIES & ATTRIBUTES
// ==========================================

func (h *ProductHandler) CreateNewBrand(c *gin.Context) {
	var req dto.CreateBrandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	brand, err := h.repo.CreateBrand(c.Request.Context(), req.Name)
	if err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create brand", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusCreated, "Brand created successfully", brand)
}

func (h *ProductHandler) GetAllBrands(c *gin.Context) {
	brands, err := h.repo.GetBrands(c.Request.Context())
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch brands", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Brands fetched successfully", brands)
}

func (h *ProductHandler) UpdateBrand(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid brand ID", nil)
		return
	}

	var req dto.UpdateBrandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.UpdateBrand(c.Request.Context(), id, req.Name); err != nil {
		if errors.Is(err, repository.ErrBrandNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Brand not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to update brand", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusOK, "Brand updated successfully", nil)
}

func (h *ProductHandler) DeleteBrand(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid brand ID", nil)
		return
	}

	if err := h.repo.DeleteBrand(c.Request.Context(), id); err != nil {
		if errors.Is(err, repository.ErrBrandNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Brand not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusConflict, "Brand is in use by existing products", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusOK, "Brand deleted successfully", nil)
}

func (h *ProductHandler) CreateNewCategory(c *gin.Context) {
	var req dto.CreateCategoryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	cat, err := h.repo.CreateCategory(c.Request.Context(), req)
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusCreated, "Category created successfully", cat)
}

func (h *ProductHandler) GetAllCategories(c *gin.Context) {
	categories, err := h.repo.GetAllCategories(c.Request.Context())
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch categories", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Categories fetched successfully", categories)
}

func (h *ProductHandler) GetCategoryById(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid category ID", nil)
		return
	}

	cat, err := h.repo.GetCategoryByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Category not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch category", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Category fetched successfully", cat)
}

func (h *ProductHandler) UpdateCategory(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid category ID", nil)
		return
	}

	var req dto.UpdateCategoryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	if err := h.repo.UpdateCategory(c.Request.Context(), id, req); err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Category not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusBadRequest, err.Error(), nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusOK, "Category updated successfully", nil)
}

func (h *ProductHandler) DeleteCategory(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid category ID", nil)
		return
	}

	if err := h.repo.DeleteCategory(c.Request.Context(), id); err != nil {
		if errors.Is(err, repository.ErrCategoryNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Category not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusConflict, "Category is in use by existing products", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusOK, "Category deleted successfully", nil)
}

func (h *ProductHandler) CreateNewAttribute(c *gin.Context) {
	var req dto.CreateAttributeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	attr, err := h.repo.CreateAttribute(c.Request.Context(), req.Name)
	if err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create attribute", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusCreated, "Attribute created successfully", attr)
}

func (h *ProductHandler) GetAllAttributes(c *gin.Context) {
	attributes, err := h.repo.GetAttributeTypes(c.Request.Context())
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attributes", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Attributes fetched successfully", attributes)
}

func (h *ProductHandler) GetAttributeById(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute ID", nil)
		return
	}

	attr, err := h.repo.GetAttributeByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrAttributeNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Attribute not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attribute", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Attribute fetched successfully", attr)
}

func (h *ProductHandler) CreateNewAttributeValue(c *gin.Context) {
	attributeId, err := uuid.Parse(c.Param("attributeId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute ID format", nil)
		return
	}

	var req dto.CreateAttributeValueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid request payload", err.Error())
		return
	}

	val, err := h.repo.CreateAttributeValue(c.Request.Context(), req, attributeId)
	if err != nil {
		if msg, ok := utils.ParsePostgresError(err); ok {
			utils.ResponseError(c, http.StatusConflict, msg, nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to create attribute value", nil)
		return
	}

	h.service.InvalidateCatalogCaches(c.Request.Context())
	utils.ResponseSuccess(c, http.StatusCreated, "Attribute value created successfully", val)
}

func (h *ProductHandler) GetAttributeValuesByAttributeId(c *gin.Context) {
	attributeId, err := uuid.Parse(c.Param("attributeId"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute ID format", nil)
		return
	}

	values, err := h.repo.GetAttributeValuesByAttributeID(c.Request.Context(), attributeId)
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attribute values", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Data fetched successfully", values)
}

func (h *ProductHandler) GetAllAttributeValues(c *gin.Context) {
	values, err := h.repo.GetAllAttributeValues(c.Request.Context())
	if err != nil {
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attribute values", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Attribute values fetched successfully", values)
}

func (h *ProductHandler) GetAttributeValueById(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		utils.ResponseError(c, http.StatusBadRequest, "Invalid attribute value ID", nil)
		return
	}

	val, err := h.repo.GetAttributeValueByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrAttributeNotFound) {
			utils.ResponseError(c, http.StatusNotFound, "Attribute value not found", nil)
			return
		}
		utils.ResponseError(c, http.StatusInternalServerError, "Failed to fetch attribute value", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Attribute value fetched successfully", val)
}