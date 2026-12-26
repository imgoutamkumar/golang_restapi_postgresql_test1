package utils

import (
    "crypto/rand"
    "errors"
    "fmt"
    "math/big"
    "time"

    "github.com/google/uuid"
    "github.com/gosimple/slug"
    "gorm.io/gorm"

    "github.com/goutamkumar/golang_restapi_postgresql_test1/internal/dto"
    "github.com/goutamkumar/golang_restapi_postgresql_test1/internal/models"
)

type UserResponse struct {
    ID        uuid.UUID `json:"id"`
    Username  string    `json:"username"`
    Email     string    `json:"email"`
    Role      string    `json:"role"`
    Avatar    string    `json:"avatar,omitempty"`     // optional
    FullName  string    `json:"full_name,omitempty"`  // optional
    Gender    string    `json:"gender,omitempty"`     // optional
    CreatedAt time.Time `json:"created_at,omitempty"` // optional
}

func ToUserResponse(user *models.User) UserResponse {
    roleName := ""
    if user.Role.Name != "" {
        roleName = user.Role.Name
    }

    return UserResponse{
        ID:       user.ID,
        Username: user.Username,
        Email:    user.Email,
        Role:     roleName,
        FullName: user.Fullname,
        Gender:   user.Gender,
        CreatedAt: user.CreatedAt,
    }
}

func IsNotFound(err error) bool {
    return errors.Is(err, gorm.ErrRecordNotFound)
}

func DeleteFileByPublicID(PublicID string) error {
    // TODO: Implement Cloudinary / AWS S3 deletion logic here
    return nil
}

// GenerateOtp generates a cryptographically secure 6-digit OTP
func GenerateOtp() string {
    // Generate a secure random number between 0 and 999999
    max := big.NewInt(1000000)
    n, err := rand.Int(rand.Reader, max)
    if err != nil {
        // Fallback (extremely rare) if the crypto engine fails
        return fmt.Sprintf("%06d", time.Now().UnixNano()%1000000)
    }
    return fmt.Sprintf("%06d", n.Int64())
}

func MapProductToResponse(p *models.Product) dto.ProductResponse {
    var variants []dto.ProductVariantResponse // Fixed typo: varients -> variants
    
    for _, v := range p.Variants {
        var variantImages []dto.ProductImageResponse
        for _, img := range v.Images {
            variantImages = append(variantImages, dto.ProductImageResponse{
                URL:       img.ImageURL,
                IsPrimary: img.IsPrimary,
                PublicID:  img.PublicID,
            })
        }

        // CRITICAL: Convert Database Paise (int64) to Frontend Display (float64)
        // e.g., 150000 / 100.0 = 1500.00
        basePriceFloat := float64(v.Price) / 100.0
        
        // Safely calculate discount percentage
        discountMultiplier := (100.0 - v.DiscountPercent) / 100.0
        finalPriceFloat := basePriceFloat * discountMultiplier

        variants = append(variants, dto.ProductVariantResponse{
            SKU:             v.Sku,
            Price:           basePriceFloat,
            DiscountPercent: v.DiscountPercent,
            FinalPrice:      finalPriceFloat, 
            Stock:           v.Stock,
            Images:          variantImages,
        })
    }

    return dto.ProductResponse{
        ID:        p.ID.String(),
        Name:      p.Name,
        ShortDesc: p.ShortDescription,
        Currency:  p.Currency,
        CreatedBy: p.CreatedBy.String(),
        CreatedAt: p.CreatedAt,
        Brand: dto.BrandResponse{
            ID:   p.BrandID.String(),
            Name: p.Brand.Name,
        },
        Variants: variants, // FIX: This was completely missing in your original code!
    }
}

func GenerateCombinations(input [][]uuid.UUID) [][]uuid.UUID {
    if len(input) == 0 {
        return [][]uuid.UUID{}
    }

    result := [][]uuid.UUID{{}}

    for _, values := range input {
        var temp [][]uuid.UUID

        for _, r := range result {
            for _, v := range values {
                combination := append([]uuid.UUID{}, r...)
                combination = append(combination, v)
                temp = append(temp, combination)
            }
        }
        result = temp
    }

    return result
}

func CalculateGrowth(current, previous float64) float64 {
    if previous == 0 {
        if current == 0 {
            return 0
        }
        return 100.0 // 100% growth if moving from 0 to something
    }
    return ((current - previous) / previous) * 100.0
}

func GenerateSlug(name string) string {
    return slug.Make(name)
}