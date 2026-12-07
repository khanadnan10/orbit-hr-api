package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "bootstrap: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	email := strings.ToLower(strings.TrimSpace(os.Getenv("BOOTSTRAP_EMAIL")))
	fullName := strings.TrimSpace(os.Getenv("BOOTSTRAP_NAME"))
	password := os.Getenv("BOOTSTRAP_PASSWORD")

	if dbURL == "" || email == "" || len(password) < 8 {
		return fmt.Errorf("DATABASE_URL, BOOTSTRAP_EMAIL, and BOOTSTRAP_PASSWORD (>=8 chars) are required")
	}
	if fullName == "" {
		fullName = "Platform Operator"
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	q := db.New(pool)
	existing, err := q.GetUserByEmail(ctx, email)
	if err == nil {
		fmt.Printf("platform operator already exists: %s (%s)\n", existing.Email, existing.ID)
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lookup user: %w", err)
	}

	pwHash, err := security.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := q.WithTx(tx)
	user, err := qtx.CreateUser(ctx, db.CreateUserParams{
		Email:              email,
		FullName:           fullName,
		Status:             "active",
		IsPlatformOperator: true,
		EmailVerifiedAt:    pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("create operator: %w", err)
	}
	if err := qtx.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{
		UserID:       user.ID,
		PasswordHash: pwHash,
	}); err != nil {
		return fmt.Errorf("store credential: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	fmt.Printf("created platform operator: %s (%s)\n", user.Email, user.ID)
	return nil
}
