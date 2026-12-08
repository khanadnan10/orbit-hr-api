package notification

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
)

var ErrValidation = errors.New("validation failed")

type DeviceDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	UserID         uuid.UUID `json:"user_id"`
	Platform       string    `json:"platform"`
	CreatedAt      time.Time `json:"created_at"`
}

type DeviceService struct {
	queries *db.Queries
}

func NewDeviceService(pool *pgxpool.Pool) *DeviceService {
	return &DeviceService{queries: db.New(pool)}
}

func (s *DeviceService) Register(ctx context.Context, tc tenancy.TenantContext, platform, fcmToken string) (DeviceDTO, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	fcmToken = strings.TrimSpace(fcmToken)
	switch platform {
	case "android", "ios", "web":
	default:
		return DeviceDTO{}, fmt.Errorf("%w: platform must be android, ios, or web", ErrValidation)
	}
	if len(fcmToken) < 10 {
		return DeviceDTO{}, fmt.Errorf("%w: valid fcm_token is required", ErrValidation)
	}

	row, err := s.queries.UpsertDeviceToken(ctx, db.UpsertDeviceTokenParams{
		OrganizationID: tc.OrganizationID,
		UserID:         tc.UserID,
		Platform:       platform,
		FcmToken:       fcmToken,
	})
	if err != nil {
		return DeviceDTO{}, fmt.Errorf("register device token: %w", err)
	}
	return DeviceDTO{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		UserID:         row.UserID,
		Platform:       row.Platform,
		CreatedAt:      row.CreatedAt,
	}, nil
}

func (s *DeviceService) Unregister(ctx context.Context, tc tenancy.TenantContext, fcmToken string) error {
	fcmToken = strings.TrimSpace(fcmToken)
	if fcmToken == "" {
		return fmt.Errorf("%w: fcm_token is required", ErrValidation)
	}
	return s.queries.DeleteDeviceToken(ctx, db.DeleteDeviceTokenParams{
		OrganizationID: tc.OrganizationID,
		UserID:         tc.UserID,
		FcmToken:       fcmToken,
	})
}
