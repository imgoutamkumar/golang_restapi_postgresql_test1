package utils

import (
	"context"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"time"

	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
	"github.com/google/uuid"
	"github.com/goutamkumar/golang_restapi_postgresql_test1/internal/config"
)

type UploadFileToCloudinaryResponse struct {
	ImageUrl  string
	Public_Id string
}

func UploadFileToCloudinary(fileHeader *multipart.FileHeader, folder string) (*UploadFileToCloudinaryResponse, error) {
	return UploadFileToCloudinaryWithContext(context.Background(), fileHeader, folder)
}

func UploadFileToCloudinaryWithContext(
	ctx context.Context,
	fileHeader *multipart.FileHeader,
	folder string,
) (*UploadFileToCloudinaryResponse, error) {
	if config.CLD == nil {
		return nil, errors.New("cloudinary client is not initialized")
	}
	if fileHeader == nil {
		return nil, errors.New("file header is nil")
	}

	file, err := fileHeader.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open uploaded file: %w", err)
	}
	defer file.Close()

	// Unique PublicID prevents overwrites during concurrent variant image uploads
	publicID := fmt.Sprintf("%d_%s", time.Now().UnixMilli(), uuid.NewString()[:8])

	uploadResult, err := config.CLD.Upload.Upload(
		ctx,
		file,
		uploader.UploadParams{
			Folder:   folder,
			PublicID: publicID,
		},
	)
	if err != nil {
		log.Printf("Failed to upload file to Cloudinary: %v", err)
		return nil, err
	}

	return &UploadFileToCloudinaryResponse{
		ImageUrl:  uploadResult.SecureURL,
		Public_Id: uploadResult.PublicID,
	}, nil
}

func DeleteFileFromCloudinary(publicID string) error {
	return DeleteFileFromCloudinaryWithContext(context.Background(), publicID)
}

func DeleteFileFromCloudinaryWithContext(ctx context.Context, publicID string) error {
	if config.CLD == nil {
		return errors.New("cloudinary client is not initialized")
	}
	if publicID == "" {
		return nil
	}

	_, err := config.CLD.Upload.Destroy(
		ctx,
		uploader.DestroyParams{
			PublicID: publicID,
		},
	)
	if err != nil {
		return fmt.Errorf("cloudinary delete failed: %w", err)
	}

	return nil
}
