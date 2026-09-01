package service

import (
	"context"
	"io"
)

type AssetService struct{}

func NewAssetService() *AssetService { return &AssetService{} }

type StoreAssetInput struct {
	SessionID    string
	Purpose      string
	ContentType  string
	ByteSize     int64
	OriginalName string
	Body         io.Reader
}

func (s *AssetService) StoreAsset(ctx context.Context, in StoreAssetInput) error {
	return ErrNotImplemented
}
