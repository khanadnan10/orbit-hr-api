package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrAccountInactive    = errors.New("account is not active")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrTokenReused        = errors.New("refresh token reuse detected")
	ErrNotFound           = errors.New("resource not found")
	ErrConflict           = errors.New("resource already exists")
	ErrValidation         = errors.New("validation failed")
	ErrForbidden          = errors.New("forbidden")
	ErrOrgSuspended       = errors.New("organization is not active")
)

// Service implements authentication, provisioning, membership, and tenant resolution.
type Service struct {
	pool          *pgxpool.Pool
	queries       *db.Queries
	jwt           *security.JWTManager
	audit         *audit.Recorder
	outbox        *notification.OutboxRecorder
	refreshPepper []byte
	refreshTTL    time.Duration
	inviteTTL     time.Duration
}

// WithOutbox attaches an OutboxRecorder for asynchronous invitation notifications.
func (s *Service) WithOutbox(o *notification.OutboxRecorder) *Service {
	s.outbox = o
	return s
}

// NewService constructs an identity Service.
func NewService(
	pool *pgxpool.Pool,
	jwt *security.JWTManager,
	auditRecorder *audit.Recorder,
	refreshPepper []byte,
	refreshTTL time.Duration,
) *Service {
	return &Service{
		pool:          pool,
		queries:       db.New(pool),
		jwt:           jwt,
		audit:         auditRecorder,
		refreshPepper: append([]byte(nil), refreshPepper...),
		refreshTTL:    refreshTTL,
		inviteTTL:     7 * 24 * time.Hour,
	}
}

type ProvisionOrganizationInput struct {
	Name          string
	Slug          string
	Timezone      string
	Locale        string
	OwnerEmail    string
	OwnerFullName string
	OwnerPassword string
}

type ProvisionOrganizationResult struct {
	Organization OrganizationDTO
	OwnerUser    UserDTO
	Membership   MembershipDTO
}

// ProvisionOrganization creates a new organization and its initial org_owner in a single transaction.
// Caller must be an authenticated platform operator.
func (s *Service) ProvisionOrganization(ctx context.Context, actor tenancy.AuthPrincipal, in ProvisionOrganizationInput) (ProvisionOrganizationResult, error) {
	if !actor.IsPlatformOperator {
		return ProvisionOrganizationResult{}, ErrForbidden
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	in.OwnerEmail = strings.ToLower(strings.TrimSpace(in.OwnerEmail))
	in.OwnerFullName = strings.TrimSpace(in.OwnerFullName)
	if in.Timezone == "" {
		in.Timezone = "Asia/Kolkata"
	}
	if in.Locale == "" {
		in.Locale = "en-IN"
	}
	if in.Name == "" || in.Slug == "" || in.OwnerEmail == "" || in.OwnerFullName == "" || len(in.OwnerPassword) < 8 {
		return ProvisionOrganizationResult{}, fmt.Errorf("%w: name, slug, owner email, owner full_name, and password (>=8 chars) are required", ErrValidation)
	}

	pwHash, err := security.HashPassword(in.OwnerPassword)
	if err != nil {
		return ProvisionOrganizationResult{}, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProvisionOrganizationResult{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	org, err := qtx.CreateOrganization(ctx, db.CreateOrganizationParams{
		Name:     in.Name,
		Slug:     in.Slug,
		Timezone: in.Timezone,
		Locale:   in.Locale,
		Status:   "active",
	})
	if err != nil {
		return ProvisionOrganizationResult{}, mapDBErr(err)
	}

	now := time.Now().UTC()
	user, err := qtx.GetUserByEmail(ctx, in.OwnerEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		user, err = qtx.CreateUser(ctx, db.CreateUserParams{
			Email:              in.OwnerEmail,
			FullName:           in.OwnerFullName,
			Status:             "active",
			IsPlatformOperator: false,
			EmailVerifiedAt:    pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return ProvisionOrganizationResult{}, mapDBErr(err)
		}
		if err := qtx.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{
			UserID:       user.ID,
			PasswordHash: pwHash,
		}); err != nil {
			return ProvisionOrganizationResult{}, fmt.Errorf("store owner credential: %w", err)
		}
	} else if err != nil {
		return ProvisionOrganizationResult{}, fmt.Errorf("lookup owner user: %w", err)
	}

	mem, err := qtx.CreateMembership(ctx, db.CreateMembershipParams{
		OrganizationID: org.ID,
		UserID:         user.ID,
		Role:           string(tenancy.RoleOrgOwner),
		Status:         "active",
		InvitedBy:      pgtype.UUID{Bytes: actor.UserID, Valid: true},
		ActivatedAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return ProvisionOrganizationResult{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &org.ID,
		ActorUserID:    &actor.UserID,
		Action:         "organization.provisioned",
		ResourceType:   "organization",
		ResourceID:     org.ID.String(),
		Metadata: map[string]any{
			"slug":          org.Slug,
			"owner_user_id": user.ID.String(),
		},
	}); err != nil {
		return ProvisionOrganizationResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProvisionOrganizationResult{}, fmt.Errorf("commit tx: %w", err)
	}

	return ProvisionOrganizationResult{
		Organization: toOrgDTO(org),
		OwnerUser:    toUserDTO(user),
		Membership:   toMembershipDTO(mem),
	}, nil
}

type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Login authenticates a user by email and password and issues an access + refresh token pair.
func (s *Service) Login(ctx context.Context, email, password string) (TokenPair, UserDTO, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return TokenPair{}, UserDTO{}, ErrInvalidCredentials
	}

	user, err := s.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, UserDTO{}, ErrInvalidCredentials
		}
		return TokenPair{}, UserDTO{}, fmt.Errorf("lookup user: %w", err)
	}

	cred, err := s.queries.GetUserCredential(ctx, user.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, UserDTO{}, ErrInvalidCredentials
		}
		return TokenPair{}, UserDTO{}, fmt.Errorf("lookup credential: %w", err)
	}

	ok, err := security.VerifyPassword(password, cred.PasswordHash)
	if err != nil || !ok {
		return TokenPair{}, UserDTO{}, ErrInvalidCredentials
	}

	if user.Status != "active" {
		return TokenPair{}, UserDTO{}, ErrAccountInactive
	}

	rawRefresh, err := security.GenerateOpaqueToken()
	if err != nil {
		return TokenPair{}, UserDTO{}, err
	}
	refreshHash := security.HashOpaqueToken(s.refreshPepper, rawRefresh)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TokenPair{}, UserDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	if _, err := qtx.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		FamilyID:  uuid.New(),
		UserID:    user.ID,
		TokenHash: refreshHash,
		ExpiresAt: time.Now().UTC().Add(s.refreshTTL),
	}); err != nil {
		return TokenPair{}, UserDTO{}, fmt.Errorf("store refresh token: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		ActorUserID:  &user.ID,
		Action:       "auth.login",
		ResourceType: "user",
		ResourceID:   user.ID.String(),
	}); err != nil {
		return TokenPair{}, UserDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, UserDTO{}, fmt.Errorf("commit tx: %w", err)
	}

	accessToken, exp, err := s.jwt.Issue(user.ID, user.IsPlatformOperator)
	if err != nil {
		return TokenPair{}, UserDTO{}, fmt.Errorf("issue access token: %w", err)
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		TokenType:    "Bearer",
		ExpiresAt:    exp,
	}, toUserDTO(user), nil
}

// Refresh rotates a refresh token and detects token reuse.
func (s *Service) Refresh(ctx context.Context, rawRefreshToken string) (TokenPair, error) {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return TokenPair{}, ErrInvalidToken
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawRefreshToken)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TokenPair{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	tok, err := qtx.GetRefreshTokenByHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, ErrInvalidToken
		}
		return TokenPair{}, fmt.Errorf("lookup refresh token: %w", err)
	}

	// Reuse detection: if an already-used token is presented again, revoke the entire token family.
	if tok.UsedAt.Valid {
		if err := qtx.RevokeRefreshTokenFamily(ctx, tok.FamilyID); err != nil {
			return TokenPair{}, fmt.Errorf("revoke family: %w", err)
		}
		_ = s.audit.Record(ctx, qtx, audit.Entry{
			ActorUserID:  &tok.UserID,
			Action:       "auth.refresh_reuse_detected",
			ResourceType: "refresh_token_family",
			ResourceID:   tok.FamilyID.String(),
		})
		if err := tx.Commit(ctx); err != nil {
			return TokenPair{}, fmt.Errorf("commit reuse revocation: %w", err)
		}
		return TokenPair{}, ErrTokenReused
	}

	if tok.RevokedAt.Valid || time.Now().UTC().After(tok.ExpiresAt) {
		return TokenPair{}, ErrInvalidToken
	}

	user, err := qtx.GetUserByID(ctx, tok.UserID)
	if err != nil {
		return TokenPair{}, fmt.Errorf("lookup user: %w", err)
	}
	if user.Status != "active" {
		return TokenPair{}, ErrAccountInactive
	}

	if err := qtx.MarkRefreshTokenUsed(ctx, tok.ID); err != nil {
		return TokenPair{}, fmt.Errorf("mark refresh token used: %w", err)
	}

	newRaw, err := security.GenerateOpaqueToken()
	if err != nil {
		return TokenPair{}, err
	}
	newHash := security.HashOpaqueToken(s.refreshPepper, newRaw)

	if _, err := qtx.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		FamilyID:  tok.FamilyID,
		UserID:    user.ID,
		TokenHash: newHash,
		ExpiresAt: time.Now().UTC().Add(s.refreshTTL),
	}); err != nil {
		return TokenPair{}, fmt.Errorf("store rotated refresh token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, fmt.Errorf("commit tx: %w", err)
	}

	accessToken, exp, err := s.jwt.Issue(user.ID, user.IsPlatformOperator)
	if err != nil {
		return TokenPair{}, fmt.Errorf("issue access token: %w", err)
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: newRaw,
		TokenType:    "Bearer",
		ExpiresAt:    exp,
	}, nil
}

// Logout revokes the refresh token family.
func (s *Service) Logout(ctx context.Context, rawRefreshToken string) error {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return nil
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawRefreshToken)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	tok, err := qtx.GetRefreshTokenByHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("lookup refresh token: %w", err)
	}

	if err := qtx.RevokeRefreshTokenFamily(ctx, tok.FamilyID); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	if err := s.audit.Record(ctx, qtx, audit.Entry{
		ActorUserID:  &tok.UserID,
		Action:       "auth.logout",
		ResourceType: "refresh_token_family",
		ResourceID:   tok.FamilyID.String(),
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RequestPasswordReset creates a 1-hour single-use reset token and enqueues an outbox email.
// Returns nil even when the email does not exist so callers can return a generic anti-enumeration response.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}

	user, err := s.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("lookup user: %w", err)
	}
	if user.Status != "active" {
		return nil
	}

	rawToken, err := security.GenerateOpaqueToken()
	if err != nil {
		return err
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawToken)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	pr, err := qtx.CreatePasswordReset(ctx, db.CreatePasswordResetParams{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().UTC().Add(1 * time.Hour),
	})
	if err != nil {
		return fmt.Errorf("create password reset: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		ActorUserID:  &user.ID,
		Action:       "auth.password_reset_requested",
		ResourceType: "password_reset",
		ResourceID:   pr.ID.String(),
	}); err != nil {
		return err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, nil, "auth.password_reset_requested", "pw_reset:"+pr.ID.String(), map[string]any{
			"recipient_email": user.Email,
			"recipient_name":  user.FullName,
			"reset_token":     rawToken,
		}); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// ConfirmPasswordReset verifies a single-use reset token, updates the Argon2id password, and revokes all refresh tokens.
func (s *Service) ConfirmPasswordReset(ctx context.Context, rawToken, newPassword string) error {
	if strings.TrimSpace(rawToken) == "" || len(newPassword) < 8 {
		return fmt.Errorf("%w: token and password (>=8 chars) are required", ErrValidation)
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawToken)

	pwHash, err := security.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrValidation, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	pr, err := qtx.GetPasswordResetByTokenHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		}
		return fmt.Errorf("lookup password reset: %w", err)
	}
	if pr.UsedAt.Valid || time.Now().UTC().After(pr.ExpiresAt) {
		return ErrInvalidToken
	}

	if err := qtx.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{
		UserID:       pr.UserID,
		PasswordHash: pwHash,
	}); err != nil {
		return fmt.Errorf("update credential: %w", err)
	}
	if err := qtx.MarkPasswordResetUsed(ctx, pr.ID); err != nil {
		return fmt.Errorf("mark password reset used: %w", err)
	}
	if err := qtx.RevokeAllUserRefreshTokens(ctx, pr.UserID); err != nil {
		return fmt.Errorf("revoke refresh tokens: %w", err)
	}
	if err := s.audit.Record(ctx, qtx, audit.Entry{
		ActorUserID:  &pr.UserID,
		Action:       "auth.password_reset_completed",
		ResourceType: "user",
		ResourceID:   pr.UserID.String(),
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// ResolveTenantContext verifies active membership and active organization status.
func (s *Service) ResolveTenantContext(ctx context.Context, userID, orgID uuid.UUID) (tenancy.TenantContext, error) {
	row, err := s.queries.GetMembershipByUserAndOrg(ctx, db.GetMembershipByUserAndOrgParams{
		OrganizationID: orgID,
		UserID:         userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return tenancy.TenantContext{}, ErrForbidden
		}
		return tenancy.TenantContext{}, fmt.Errorf("resolve membership: %w", err)
	}

	if row.OrganizationStatus != "active" {
		return tenancy.TenantContext{}, ErrOrgSuspended
	}
	if row.Status != "active" {
		return tenancy.TenantContext{}, ErrForbidden
	}

	return tenancy.TenantContext{
		OrganizationID: row.OrganizationID,
		MembershipID:   row.ID,
		UserID:         row.UserID,
		Role:           tenancy.Role(row.Role),
	}, nil
}

type InviteMemberInput struct {
	Email    string
	FullName string
	Role     string
}

type InviteMemberResult struct {
	Membership      MembershipDTO `json:"membership"`
	InvitationToken string        `json:"invitation_token,omitempty"`
}

// InviteMember creates an invited membership in the caller's organization and issues an invitation token.
func (s *Service) InviteMember(ctx context.Context, tc tenancy.TenantContext, in InviteMemberInput) (InviteMemberResult, error) {
	if !tc.HasPermission(tenancy.PermMembershipInvite) {
		return InviteMemberResult{}, ErrForbidden
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.FullName = strings.TrimSpace(in.FullName)
	if in.Email == "" || in.FullName == "" || !tenancy.IsValidRole(in.Role) {
		return InviteMemberResult{}, fmt.Errorf("%w: valid email, full_name, and role are required", ErrValidation)
	}

	rawToken, err := security.GenerateOpaqueToken()
	if err != nil {
		return InviteMemberResult{}, err
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawToken)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return InviteMemberResult{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	user, err := qtx.GetUserByEmail(ctx, in.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		user, err = qtx.CreateUser(ctx, db.CreateUserParams{
			Email:              in.Email,
			FullName:           in.FullName,
			Status:             "invited",
			IsPlatformOperator: false,
		})
		if err != nil {
			return InviteMemberResult{}, mapDBErr(err)
		}
	} else if err != nil {
		return InviteMemberResult{}, fmt.Errorf("lookup user: %w", err)
	}

	mem, err := qtx.CreateMembership(ctx, db.CreateMembershipParams{
		OrganizationID: tc.OrganizationID,
		UserID:         user.ID,
		Role:           in.Role,
		Status:         "invited",
		InvitedBy:      pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil {
		return InviteMemberResult{}, mapDBErr(err)
	}

	if _, err := qtx.CreateInvitation(ctx, db.CreateInvitationParams{
		OrganizationID: tc.OrganizationID,
		MembershipID:   mem.ID,
		TokenHash:      tokenHash,
		ExpiresAt:      time.Now().UTC().Add(s.inviteTTL),
	}); err != nil {
		return InviteMemberResult{}, fmt.Errorf("create invitation: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "membership.invited",
		ResourceType:   "membership",
		ResourceID:     mem.ID.String(),
		Metadata: map[string]any{
			"role": in.Role,
		},
	}); err != nil {
		return InviteMemberResult{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "membership.invited", "invite:"+mem.ID.String(), map[string]any{
			"membership_id":    mem.ID.String(),
			"recipient_email":  in.Email,
			"recipient_name":   in.FullName,
			"role":             in.Role,
			"invitation_token": rawToken,
		}); err != nil {
			return InviteMemberResult{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return InviteMemberResult{}, fmt.Errorf("commit tx: %w", err)
	}

	return InviteMemberResult{
		Membership:      toMembershipDTO(mem),
		InvitationToken: rawToken,
	}, nil
}

// AcceptInvitation activates an invited user & membership using the invitation token.
func (s *Service) AcceptInvitation(ctx context.Context, rawToken, password string) (MembershipDTO, error) {
	if strings.TrimSpace(rawToken) == "" || len(password) < 8 {
		return MembershipDTO{}, fmt.Errorf("%w: token and password (>=8 chars) are required", ErrValidation)
	}
	tokenHash := security.HashOpaqueToken(s.refreshPepper, rawToken)

	pwHash, err := security.HashPassword(password)
	if err != nil {
		return MembershipDTO{}, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MembershipDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	inv, err := qtx.GetInvitationByTokenHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MembershipDTO{}, ErrInvalidToken
		}
		return MembershipDTO{}, fmt.Errorf("lookup invitation: %w", err)
	}

	if inv.AcceptedAt.Valid || time.Now().UTC().After(inv.ExpiresAt) {
		return MembershipDTO{}, ErrInvalidToken
	}

	if _, err := qtx.ActivateUser(ctx, inv.UserID); err != nil {
		return MembershipDTO{}, fmt.Errorf("activate user: %w", err)
	}
	if err := qtx.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{
		UserID:       inv.UserID,
		PasswordHash: pwHash,
	}); err != nil {
		return MembershipDTO{}, fmt.Errorf("set credential: %w", err)
	}

	mem, err := qtx.UpdateMembershipRoleAndStatus(ctx, db.UpdateMembershipRoleAndStatusParams{
		OrganizationID: inv.OrganizationID,
		ID:             inv.MembershipID,
		Role:           inv.Role,
		Status:         "active",
	})
	if err != nil {
		return MembershipDTO{}, fmt.Errorf("activate membership: %w", err)
	}

	if err := qtx.MarkInvitationAccepted(ctx, inv.ID); err != nil {
		return MembershipDTO{}, fmt.Errorf("mark invitation accepted: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &inv.OrganizationID,
		ActorUserID:    &inv.UserID,
		Action:         "membership.activated",
		ResourceType:   "membership",
		ResourceID:     inv.MembershipID.String(),
	}); err != nil {
		return MembershipDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MembershipDTO{}, fmt.Errorf("commit tx: %w", err)
	}

	return toMembershipDTO(mem), nil
}

// UpdateMembership updates a membership's role or status strictly within tc.OrganizationID.
func (s *Service) UpdateMembership(ctx context.Context, tc tenancy.TenantContext, membershipID uuid.UUID, role, status string) (MembershipDTO, error) {
	if !tc.HasPermission(tenancy.PermMembershipManage) {
		return MembershipDTO{}, ErrForbidden
	}
	if !tenancy.IsValidRole(role) {
		return MembershipDTO{}, fmt.Errorf("%w: invalid role", ErrValidation)
	}
	switch status {
	case "active", "suspended", "revoked":
	default:
		return MembershipDTO{}, fmt.Errorf("%w: invalid status", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MembershipDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	mem, err := qtx.UpdateMembershipRoleAndStatus(ctx, db.UpdateMembershipRoleAndStatusParams{
		OrganizationID: tc.OrganizationID,
		ID:             membershipID,
		Role:           role,
		Status:         status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MembershipDTO{}, ErrNotFound
		}
		return MembershipDTO{}, fmt.Errorf("update membership: %w", err)
	}

	if status == "revoked" || status == "suspended" {
		if err := qtx.RevokeAllUserRefreshTokens(ctx, mem.UserID); err != nil {
			return MembershipDTO{}, fmt.Errorf("revoke user tokens: %w", err)
		}
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "membership.updated",
		ResourceType:   "membership",
		ResourceID:     mem.ID.String(),
		Metadata: map[string]any{
			"role":   role,
			"status": status,
		},
	}); err != nil {
		return MembershipDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MembershipDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toMembershipDTO(mem), nil
}

// ListMemberships lists memberships strictly scoped to tc.OrganizationID.
func (s *Service) ListMemberships(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]OrganizationMembershipDTO, error) {
	if !tc.HasPermission(tenancy.PermMembershipRead) {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.queries.ListMembershipsByOrganization(ctx, db.ListMembershipsByOrganizationParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}

	out := make([]OrganizationMembershipDTO, 0, len(rows))
	for _, r := range rows {
		var act *time.Time
		if r.ActivatedAt.Valid {
			t := r.ActivatedAt.Time
			act = &t
		}
		out = append(out, OrganizationMembershipDTO{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			UserID:         r.UserID,
			Email:          r.Email,
			FullName:       r.FullName,
			Role:           r.Role,
			Status:         r.Status,
			ActivatedAt:    act,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, nil
}

// GetMe returns the authenticated user's profile and their memberships.
func (s *Service) GetMe(ctx context.Context, userID uuid.UUID) (UserDTO, []UserMembershipSummaryDTO, error) {
	u, err := s.queries.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return UserDTO{}, nil, ErrNotFound
		}
		return UserDTO{}, nil, fmt.Errorf("get user: %w", err)
	}

	rows, err := s.queries.ListMembershipsByUser(ctx, userID)
	if err != nil {
		return UserDTO{}, nil, fmt.Errorf("list user memberships: %w", err)
	}

	mems := make([]UserMembershipSummaryDTO, 0, len(rows))
	for _, r := range rows {
		mems = append(mems, UserMembershipSummaryDTO{
			MembershipID:       r.ID,
			OrganizationID:     r.OrganizationID,
			OrganizationName:   r.OrganizationName,
			OrganizationSlug:   r.OrganizationSlug,
			OrganizationStatus: r.OrganizationStatus,
			Role:               r.Role,
			Status:             r.Status,
		})
	}
	return toUserDTO(u), mems, nil
}

// GetOrganization returns the organization for the resolved tenant context.
func (s *Service) GetOrganization(ctx context.Context, tc tenancy.TenantContext) (OrganizationDTO, error) {
	if !tc.HasPermission(tenancy.PermOrgRead) {
		return OrganizationDTO{}, ErrForbidden
	}
	org, err := s.queries.GetOrganizationByID(ctx, tc.OrganizationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return OrganizationDTO{}, ErrNotFound
		}
		return OrganizationDTO{}, fmt.Errorf("get organization: %w", err)
	}
	return toOrgDTO(org), nil
}

// UpdateOrganizationStatus updates an organization's lifecycle status (platform operator only).
func (s *Service) UpdateOrganizationStatus(ctx context.Context, actor tenancy.AuthPrincipal, orgID uuid.UUID, status string) (OrganizationDTO, error) {
	if !actor.IsPlatformOperator {
		return OrganizationDTO{}, ErrForbidden
	}
	switch status {
	case "active", "suspended", "closed":
	default:
		return OrganizationDTO{}, fmt.Errorf("%w: invalid status", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return OrganizationDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	org, err := qtx.UpdateOrganizationStatus(ctx, db.UpdateOrganizationStatusParams{
		ID:     orgID,
		Status: status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return OrganizationDTO{}, ErrNotFound
		}
		return OrganizationDTO{}, fmt.Errorf("update organization status: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &org.ID,
		ActorUserID:    &actor.UserID,
		Action:         "organization.status_updated",
		ResourceType:   "organization",
		ResourceID:     org.ID.String(),
		Metadata:       map[string]any{"status": status},
	}); err != nil {
		return OrganizationDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return OrganizationDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toOrgDTO(org), nil
}

func mapDBErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}
