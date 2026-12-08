package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/mail"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/push"
)

// SMTPDispatcher resolves event recipients from PostgreSQL, renders templates, and dispatches via email and/or FCM push.
type SMTPDispatcher struct {
	queries      db.Querier
	sender       mail.Sender
	pushSender   push.Sender
	publicAppURL string
	fallbackTo   string
	log          *slog.Logger
}

func NewSMTPDispatcher(q db.Querier, sender mail.Sender, publicAppURL, fallbackTo string, log *slog.Logger) *SMTPDispatcher {
	if publicAppURL == "" {
		publicAppURL = "http://localhost:3000"
	}
	return &SMTPDispatcher{
		queries:      q,
		sender:       sender,
		publicAppURL: strings.TrimRight(publicAppURL, "/"),
		fallbackTo:   strings.TrimSpace(fallbackTo),
		log:          log,
	}
}

// WithPush attaches an optional FCM push sender to dispatch mobile/web notifications alongside email.
func (d *SMTPDispatcher) WithPush(p push.Sender) *SMTPDispatcher {
	d.pushSender = p
	return d
}

type EmailMessage struct {
	To      string
	Subject string
	Body    string
}

type resolvedNotification struct {
	Email      EmailMessage
	PushUserID *uuid.UUID
	PushTitle  string
	PushBody   string
	PushData   map[string]string
}

// Handle resolves the recipient and sends email and/or FCM push. Never logs payload secrets/tokens.
func (d *SMTPDispatcher) Handle(ctx context.Context, ev db.OutboxEvent) error {
	res, err := d.resolve(ctx, ev)
	if err != nil {
		return err
	}

	if d.sender != nil && res.Email.To != "" {
		d.log.InfoContext(ctx, "sending notification email",
			slog.String("event_id", ev.ID.String()),
			slog.String("event_type", ev.EventType),
		)
		if err := d.sender.Send(ctx, res.Email.To, res.Email.Subject, res.Email.Body); err != nil {
			return err
		}
	}

	if d.pushSender != nil && res.PushUserID != nil && ev.OrganizationID.Valid && res.PushTitle != "" {
		orgID := uuid.UUID(ev.OrganizationID.Bytes)
		tokens, err := d.queries.ListDeviceTokensByUser(ctx, db.ListDeviceTokensByUserParams{
			OrganizationID: orgID,
			UserID:         *res.PushUserID,
		})
		if err != nil {
			return fmt.Errorf("list device tokens: %w", err)
		}
		for _, dt := range tokens {
			err := d.pushSender.Send(ctx, dt.FcmToken, res.PushTitle, res.PushBody, res.PushData)
			if errors.Is(err, push.ErrUnregisteredToken) {
				_ = d.queries.DeleteDeviceTokenByValue(ctx, dt.FcmToken)
				continue
			}
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// BuildEmail resolves recipient email from DB and renders a human-readable email.
func (d *SMTPDispatcher) BuildEmail(ctx context.Context, ev db.OutboxEvent) (EmailMessage, error) {
	res, err := d.resolve(ctx, ev)
	if err != nil {
		return EmailMessage{}, err
	}
	return res.Email, nil
}

func (d *SMTPDispatcher) resolve(ctx context.Context, ev db.OutboxEvent) (resolvedNotification, error) {
	if ev.EventType == "auth.password_reset_requested" {
		var p struct {
			RecipientEmail string `json:"recipient_email"`
			RecipientName  string `json:"recipient_name"`
			ResetToken     string `json:"reset_token"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode password reset payload: %w", err)
		}
		resetURL := fmt.Sprintf("%s/reset-password?token=%s", d.publicAppURL, p.ResetToken)
		return resolvedNotification{
			Email: EmailMessage{
				To:      p.RecipientEmail,
				Subject: "Reset your Orbit HR password",
				Body: fmt.Sprintf("Hi %s,\n\nWe received a request to reset your Orbit HR password.\n\nReset your password here (valid for 1 hour):\n%s\n",
					p.RecipientName, resetURL),
			},
		}, nil
	}

	if !ev.OrganizationID.Valid {
		return resolvedNotification{}, fmt.Errorf("outbox event %s missing organization_id", ev.ID)
	}
	orgID := uuid.UUID(ev.OrganizationID.Bytes)

	switch ev.EventType {
	case "membership.invited":
		var p struct {
			RecipientEmail  string `json:"recipient_email"`
			RecipientName   string `json:"recipient_name"`
			Role            string `json:"role"`
			InvitationToken string `json:"invitation_token"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode invite payload: %w", err)
		}
		org, err := d.queries.GetOrganizationByID(ctx, orgID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup organization: %w", err)
		}
		activateURL := fmt.Sprintf("%s/accept-invitation?token=%s", d.publicAppURL, p.InvitationToken)
		return resolvedNotification{
			Email: EmailMessage{
				To:      p.RecipientEmail,
				Subject: fmt.Sprintf("You're invited to join %s on Orbit HR", org.Name),
				Body: fmt.Sprintf("Hi %s,\n\nYou have been invited to join %s as %s.\n\nActivate your account here:\n%s\n",
					p.RecipientName, org.Name, p.Role, activateURL),
			},
		}, nil

	case "leave.requested":
		var p struct {
			LeaveRequestID string `json:"leave_request_id"`
			EmployeeID     string `json:"employee_id"`
			Days           string `json:"days"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode leave.requested payload: %w", err)
		}
		empID, err := uuid.Parse(p.EmployeeID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("invalid employee_id: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             empID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup employee: %w", err)
		}
		to := d.fallbackTo
		var mgrUserID *uuid.UUID
		if emp.ReportingManagerID.Valid {
			mgr, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
				OrganizationID: orgID,
				ID:             uuid.UUID(emp.ReportingManagerID.Bytes),
			})
			if err == nil {
				if mgr.WorkEmail != "" {
					to = mgr.WorkEmail
				}
				if mgr.UserID.Valid {
					uid := uuid.UUID(mgr.UserID.Bytes)
					mgrUserID = &uid
				}
			}
		}
		title := fmt.Sprintf("Leave request from %s", emp.FullName)
		body := fmt.Sprintf("%s requested %s day(s) of leave.", emp.FullName, p.Days)
		return resolvedNotification{
			Email: EmailMessage{
				To:      to,
				Subject: fmt.Sprintf("Leave request from %s (%s day(s))", emp.FullName, p.Days),
				Body: fmt.Sprintf("%s (%s) submitted a leave request for %s day(s).\n\nRequest ID: %s\n",
					emp.FullName, emp.EmployeeNumber, p.Days, p.LeaveRequestID),
			},
			PushUserID: mgrUserID,
			PushTitle:  title,
			PushBody:   body,
			PushData: map[string]string{
				"event_type":       ev.EventType,
				"leave_request_id": p.LeaveRequestID,
			},
		}, nil

	case "leave.approved", "leave.rejected", "leave.cancelled":
		var p struct {
			LeaveRequestID string `json:"leave_request_id"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode leave decision payload: %w", err)
		}
		reqID, err := uuid.Parse(p.LeaveRequestID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("invalid leave_request_id: %w", err)
		}
		lr, err := d.queries.GetLeaveRequestByID(ctx, db.GetLeaveRequestByIDParams{
			OrganizationID: orgID,
			ID:             reqID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup leave request: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             lr.EmployeeID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup employee: %w", err)
		}
		statusWord := strings.TrimPrefix(ev.EventType, "leave.")
		startStr := lr.StartDate.Time.Format("2006-01-02")
		endStr := lr.EndDate.Time.Format("2006-01-02")
		var empUID *uuid.UUID
		if emp.UserID.Valid {
			u := uuid.UUID(emp.UserID.Bytes)
			empUID = &u
		}
		return resolvedNotification{
			Email: EmailMessage{
				To:      emp.WorkEmail,
				Subject: fmt.Sprintf("Your leave request was %s", statusWord),
				Body: fmt.Sprintf("Hi %s,\n\nYour leave request (%s to %s) has been %s.\n",
					emp.FullName, startStr, endStr, statusWord),
			},
			PushUserID: empUID,
			PushTitle:  fmt.Sprintf("Leave %s", statusWord),
			PushBody:   fmt.Sprintf("Your leave (%s to %s) was %s.", startStr, endStr, statusWord),
			PushData: map[string]string{
				"event_type":       ev.EventType,
				"leave_request_id": p.LeaveRequestID,
			},
		}, nil

	case "attendance.correction.approved", "attendance.correction.rejected":
		var p struct {
			CorrectionID string `json:"correction_id"`
			Status       string `json:"status"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode attendance correction payload: %w", err)
		}
		corrID, err := uuid.Parse(p.CorrectionID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("invalid correction_id: %w", err)
		}
		corr, err := d.queries.GetAttendanceCorrectionByID(ctx, db.GetAttendanceCorrectionByIDParams{
			OrganizationID: orgID,
			ID:             corrID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup attendance correction: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             corr.EmployeeID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup employee: %w", err)
		}
		dateStr := corr.AttendanceDate.Time.Format("2006-01-02")
		var empUID *uuid.UUID
		if emp.UserID.Valid {
			u := uuid.UUID(emp.UserID.Bytes)
			empUID = &u
		}
		return resolvedNotification{
			Email: EmailMessage{
				To:      emp.WorkEmail,
				Subject: fmt.Sprintf("Attendance regularization %s", corr.Status),
				Body: fmt.Sprintf("Hi %s,\n\nYour attendance regularization request for %s was %s.\n",
					emp.FullName, dateStr, corr.Status),
			},
			PushUserID: empUID,
			PushTitle:  fmt.Sprintf("Attendance %s", corr.Status),
			PushBody:   fmt.Sprintf("Your regularization for %s was %s.", dateStr, corr.Status),
			PushData: map[string]string{
				"event_type":    ev.EventType,
				"correction_id": p.CorrectionID,
			},
		}, nil

	case "expense.approved", "expense.rejected", "expense.reimbursed":
		var p struct {
			ClaimID string `json:"claim_id"`
			Status  string `json:"status"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode expense payload: %w", err)
		}
		claimID, err := uuid.Parse(p.ClaimID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("invalid claim_id: %w", err)
		}
		claims, err := d.queries.ListExpenseClaims(ctx, db.ListExpenseClaimsParams{
			OrganizationID: orgID,
			Limit:          100,
			Offset:         0,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup expense claims: %w", err)
		}
		var empID uuid.UUID
		var found bool
		for _, c := range claims {
			if c.ID == claimID {
				empID = c.EmployeeID
				found = true
				break
			}
		}
		if !found {
			return resolvedNotification{}, nil
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             empID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup employee: %w", err)
		}
		var empUID *uuid.UUID
		if emp.UserID.Valid {
			u := uuid.UUID(emp.UserID.Bytes)
			empUID = &u
		}
		return resolvedNotification{
			Email: EmailMessage{
				To:      emp.WorkEmail,
				Subject: fmt.Sprintf("Expense claim %s", p.Status),
				Body:    fmt.Sprintf("Hi %s,\n\nYour expense claim (%s) has been %s.\n", emp.FullName, p.ClaimID, p.Status),
			},
			PushUserID: empUID,
			PushTitle:  fmt.Sprintf("Expense %s", p.Status),
			PushBody:   fmt.Sprintf("Your expense claim was %s.", p.Status),
			PushData: map[string]string{
				"event_type": ev.EventType,
				"claim_id":   p.ClaimID,
			},
		}, nil

	case "performance.review_completed":
		var p struct {
			ReviewID   string `json:"review_id"`
			EmployeeID string `json:"employee_id"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return resolvedNotification{}, fmt.Errorf("decode performance review payload: %w", err)
		}
		empID, err := uuid.Parse(p.EmployeeID)
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("invalid employee_id: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             empID,
		})
		if err != nil {
			return resolvedNotification{}, fmt.Errorf("lookup employee: %w", err)
		}
		var empUID *uuid.UUID
		if emp.UserID.Valid {
			u := uuid.UUID(emp.UserID.Bytes)
			empUID = &u
		}
		return resolvedNotification{
			Email: EmailMessage{
				To:      emp.WorkEmail,
				Subject: "Your performance review is complete",
				Body:    fmt.Sprintf("Hi %s,\n\nYour manager has completed your performance review.\n", emp.FullName),
			},
			PushUserID: empUID,
			PushTitle:  "Performance review completed",
			PushBody:   "Your manager has completed your performance review.",
			PushData: map[string]string{
				"event_type": ev.EventType,
				"review_id":  p.ReviewID,
			},
		}, nil

	default:
		return resolvedNotification{
			Email: EmailMessage{
				To:      d.fallbackTo,
				Subject: "Orbit HR notification: " + ev.EventType,
				Body:    fmt.Sprintf("Event %s (%s) occurred.", ev.EventType, ev.ID),
			},
		}, nil
	}
}
