package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/mail"
)

// SMTPDispatcher resolves event recipients from PostgreSQL, renders templates, and sends emails.
type SMTPDispatcher struct {
	queries      db.Querier
	sender       mail.Sender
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

type EmailMessage struct {
	To      string
	Subject string
	Body    string
}

// Handle resolves the recipient and sends the rendered email. Never logs payload secrets/tokens.
func (d *SMTPDispatcher) Handle(ctx context.Context, ev db.OutboxEvent) error {
	msg, err := d.BuildEmail(ctx, ev)
	if err != nil {
		return err
	}
	if msg.To == "" {
		d.log.WarnContext(ctx, "no recipient resolved for outbox event; skipping send",
			slog.String("event_id", ev.ID.String()),
			slog.String("event_type", ev.EventType),
		)
		return nil
	}

	d.log.InfoContext(ctx, "sending notification email",
		slog.String("event_id", ev.ID.String()),
		slog.String("event_type", ev.EventType),
	)
	return d.sender.Send(ctx, msg.To, msg.Subject, msg.Body)
}

// BuildEmail resolves recipient email from DB and renders a human-readable email.
func (d *SMTPDispatcher) BuildEmail(ctx context.Context, ev db.OutboxEvent) (EmailMessage, error) {
	if ev.EventType == "auth.password_reset_requested" {
		var p struct {
			RecipientEmail string `json:"recipient_email"`
			RecipientName  string `json:"recipient_name"`
			ResetToken     string `json:"reset_token"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return EmailMessage{}, fmt.Errorf("decode password reset payload: %w", err)
		}
		resetURL := fmt.Sprintf("%s/reset-password?token=%s", d.publicAppURL, p.ResetToken)
		return EmailMessage{
			To:      p.RecipientEmail,
			Subject: "Reset your Orbit HR password",
			Body: fmt.Sprintf("Hi %s,\n\nWe received a request to reset your Orbit HR password.\n\nReset your password here (valid for 1 hour):\n%s\n",
				p.RecipientName, resetURL),
		}, nil
	}

	if !ev.OrganizationID.Valid {
		return EmailMessage{}, fmt.Errorf("outbox event %s missing organization_id", ev.ID)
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
			return EmailMessage{}, fmt.Errorf("decode invite payload: %w", err)
		}
		org, err := d.queries.GetOrganizationByID(ctx, orgID)
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup organization: %w", err)
		}
		activateURL := fmt.Sprintf("%s/accept-invitation?token=%s", d.publicAppURL, p.InvitationToken)
		return EmailMessage{
			To:      p.RecipientEmail,
			Subject: fmt.Sprintf("You're invited to join %s on Orbit HR", org.Name),
			Body: fmt.Sprintf("Hi %s,\n\nYou have been invited to join %s as %s.\n\nActivate your account here:\n%s\n",
				p.RecipientName, org.Name, p.Role, activateURL),
		}, nil

	case "leave.requested":
		var p struct {
			LeaveRequestID string `json:"leave_request_id"`
			EmployeeID     string `json:"employee_id"`
			Days           string `json:"days"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return EmailMessage{}, fmt.Errorf("decode leave.requested payload: %w", err)
		}
		empID, err := uuid.Parse(p.EmployeeID)
		if err != nil {
			return EmailMessage{}, fmt.Errorf("invalid employee_id: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             empID,
		})
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup employee: %w", err)
		}
		to := d.fallbackTo
		if emp.ReportingManagerID.Valid {
			mgr, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
				OrganizationID: orgID,
				ID:             uuid.UUID(emp.ReportingManagerID.Bytes),
			})
			if err == nil && mgr.WorkEmail != "" {
				to = mgr.WorkEmail
			}
		}
		return EmailMessage{
			To:      to,
			Subject: fmt.Sprintf("Leave request from %s (%s day(s))", emp.FullName, p.Days),
			Body: fmt.Sprintf("%s (%s) submitted a leave request for %s day(s).\n\nRequest ID: %s\n",
				emp.FullName, emp.EmployeeNumber, p.Days, p.LeaveRequestID),
		}, nil

	case "leave.approved", "leave.rejected", "leave.cancelled":
		var p struct {
			LeaveRequestID string `json:"leave_request_id"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return EmailMessage{}, fmt.Errorf("decode leave decision payload: %w", err)
		}
		reqID, err := uuid.Parse(p.LeaveRequestID)
		if err != nil {
			return EmailMessage{}, fmt.Errorf("invalid leave_request_id: %w", err)
		}
		lr, err := d.queries.GetLeaveRequestByID(ctx, db.GetLeaveRequestByIDParams{
			OrganizationID: orgID,
			ID:             reqID,
		})
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup leave request: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             lr.EmployeeID,
		})
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup employee: %w", err)
		}
		statusWord := strings.TrimPrefix(ev.EventType, "leave.")
		return EmailMessage{
			To:      emp.WorkEmail,
			Subject: fmt.Sprintf("Your leave request was %s", statusWord),
			Body: fmt.Sprintf("Hi %s,\n\nYour leave request (%s to %s) has been %s.\n",
				emp.FullName,
				lr.StartDate.Time.Format("2006-01-02"),
				lr.EndDate.Time.Format("2006-01-02"),
				statusWord),
		}, nil

	case "attendance.correction.approved", "attendance.correction.rejected":
		var p struct {
			CorrectionID string `json:"correction_id"`
			Status       string `json:"status"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return EmailMessage{}, fmt.Errorf("decode attendance correction payload: %w", err)
		}
		corrID, err := uuid.Parse(p.CorrectionID)
		if err != nil {
			return EmailMessage{}, fmt.Errorf("invalid correction_id: %w", err)
		}
		corr, err := d.queries.GetAttendanceCorrectionByID(ctx, db.GetAttendanceCorrectionByIDParams{
			OrganizationID: orgID,
			ID:             corrID,
		})
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup attendance correction: %w", err)
		}
		emp, err := d.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
			OrganizationID: orgID,
			ID:             corr.EmployeeID,
		})
		if err != nil {
			return EmailMessage{}, fmt.Errorf("lookup employee: %w", err)
		}
		return EmailMessage{
			To:      emp.WorkEmail,
			Subject: fmt.Sprintf("Attendance regularization %s", corr.Status),
			Body: fmt.Sprintf("Hi %s,\n\nYour attendance regularization request for %s was %s.\n",
				emp.FullName,
				corr.AttendanceDate.Time.Format("2006-01-02"),
				corr.Status),
		}, nil

	default:
		return EmailMessage{
			To:      d.fallbackTo,
			Subject: "Orbit HR notification: " + ev.EventType,
			Body:    fmt.Sprintf("Event %s (%s) occurred.", ev.EventType, ev.ID),
		}, nil
	}
}
