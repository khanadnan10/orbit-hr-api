package identity

import (
	"time"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
)

type UserDTO struct {
	ID                 uuid.UUID `json:"id"`
	Email              string    `json:"email"`
	FullName           string    `json:"full_name"`
	Status             string    `json:"status"`
	IsPlatformOperator bool      `json:"is_platform_operator"`
	CreatedAt          time.Time `json:"created_at"`
}

type OrganizationDTO struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Timezone  string    `json:"timezone"`
	Locale    string    `json:"locale"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type MembershipDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	UserID         uuid.UUID  `json:"user_id"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	ActivatedAt    *time.Time `json:"activated_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type OrganizationMembershipDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	UserID         uuid.UUID  `json:"user_id"`
	Email          string     `json:"email"`
	FullName       string     `json:"full_name"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	ActivatedAt    *time.Time `json:"activated_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type UserMembershipSummaryDTO struct {
	MembershipID       uuid.UUID `json:"membership_id"`
	OrganizationID     uuid.UUID `json:"organization_id"`
	OrganizationName   string    `json:"organization_name"`
	OrganizationSlug   string    `json:"organization_slug"`
	OrganizationStatus string    `json:"organization_status"`
	Role               string    `json:"role"`
	Status             string    `json:"status"`
}

func toUserDTO(u db.User) UserDTO {
	return UserDTO{
		ID:                 u.ID,
		Email:              u.Email,
		FullName:           u.FullName,
		Status:             u.Status,
		IsPlatformOperator: u.IsPlatformOperator,
		CreatedAt:          u.CreatedAt,
	}
}

func toOrgDTO(o db.Organization) OrganizationDTO {
	return OrganizationDTO{
		ID:        o.ID,
		Name:      o.Name,
		Slug:      o.Slug,
		Timezone:  o.Timezone,
		Locale:    o.Locale,
		Status:    o.Status,
		CreatedAt: o.CreatedAt,
	}
}

func toMembershipDTO(m db.Membership) MembershipDTO {
	var act *time.Time
	if m.ActivatedAt.Valid {
		t := m.ActivatedAt.Time
		act = &t
	}
	return MembershipDTO{
		ID:             m.ID,
		OrganizationID: m.OrganizationID,
		UserID:         m.UserID,
		Role:           m.Role,
		Status:         m.Status,
		ActivatedAt:    act,
		CreatedAt:      m.CreatedAt,
	}
}
