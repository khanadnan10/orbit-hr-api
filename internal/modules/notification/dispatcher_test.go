package notification_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
)

type stubQuerier struct {
	db.Querier
	org          db.Organization
	employees    map[uuid.UUID]db.Employee
	leaveReq     db.LeaveRequest
	correction   db.AttendanceCorrection
	deviceTokens map[uuid.UUID][]db.DeviceToken
	deletedToken string
}

func (s *stubQuerier) GetOrganizationByID(context.Context, uuid.UUID) (db.Organization, error) {
	return s.org, nil
}

func (s *stubQuerier) GetEmployeeByID(_ context.Context, arg db.GetEmployeeByIDParams) (db.Employee, error) {
	return s.employees[arg.ID], nil
}

func (s *stubQuerier) GetLeaveRequestByID(context.Context, db.GetLeaveRequestByIDParams) (db.LeaveRequest, error) {
	return s.leaveReq, nil
}

func (s *stubQuerier) GetAttendanceCorrectionByID(context.Context, db.GetAttendanceCorrectionByIDParams) (db.AttendanceCorrection, error) {
	return s.correction, nil
}

func (s *stubQuerier) ListDeviceTokensByUser(_ context.Context, arg db.ListDeviceTokensByUserParams) ([]db.DeviceToken, error) {
	return s.deviceTokens[arg.UserID], nil
}

func (s *stubQuerier) DeleteDeviceTokenByValue(_ context.Context, fcmToken string) error {
	s.deletedToken = fcmToken
	return nil
}

type recordingPush struct {
	sent []struct {
		token string
		title string
		body  string
		data  map[string]string
	}
}

func (p *recordingPush) Send(_ context.Context, token, title, body string, data map[string]string) error {
	p.sent = append(p.sent, struct {
		token string
		title string
		body  string
		data  map[string]string
	}{token: token, title: title, body: body, data: data})
	return nil
}

type recordingSender struct {
	sent []notification.EmailMessage
}

func (r *recordingSender) Send(_ context.Context, to, subject, body string) error {
	r.sent = append(r.sent, notification.EmailMessage{To: to, Subject: subject, Body: body})
	return nil
}

func TestSMTPDispatcherTemplatesAndRecipients(t *testing.T) {
	orgID := uuid.New()
	empID := uuid.New()
	empUserID := uuid.New()
	mgrID := uuid.New()
	mgrUserID := uuid.New()
	reqID := uuid.New()
	corrID := uuid.New()

	q := &stubQuerier{
		org: db.Organization{ID: orgID, Name: "Acme India"},
		employees: map[uuid.UUID]db.Employee{
			empID: {
				ID:                 empID,
				OrganizationID:     orgID,
				UserID:             pgtype.UUID{Bytes: empUserID, Valid: true},
				EmployeeNumber:     "EMP-01",
				FullName:           "Aarav Sharma",
				WorkEmail:          "aarav@acme.test",
				ReportingManagerID: pgtype.UUID{Bytes: mgrID, Valid: true},
			},
			mgrID: {
				ID:             mgrID,
				OrganizationID: orgID,
				UserID:         pgtype.UUID{Bytes: mgrUserID, Valid: true},
				EmployeeNumber: "EMP-00",
				FullName:       "Priya Manager",
				WorkEmail:      "priya@acme.test",
			},
		},
		deviceTokens: map[uuid.UUID][]db.DeviceToken{
			mgrUserID: {{FcmToken: "mgr-fcm-token-123"}},
			empUserID: {{FcmToken: "emp-fcm-token-456"}},
		},
		leaveReq: db.LeaveRequest{
			ID:         reqID,
			EmployeeID: empID,
			StartDate:  pgtype.Date{Time: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), Valid: true},
			EndDate:    pgtype.Date{Time: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), Valid: true},
		},
		correction: db.AttendanceCorrection{
			ID:             corrID,
			EmployeeID:     empID,
			AttendanceDate: pgtype.Date{Time: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), Valid: true},
			Status:         "approved",
		},
	}

	sender := &recordingSender{}
	pushRec := &recordingPush{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	disp := notification.NewSMTPDispatcher(q, sender, "https://app.orbit.test", "fallback@orbit.test", log).WithPush(pushRec)

	ctx := context.Background()
	pgOrg := pgtype.UUID{Bytes: orgID, Valid: true}

	// 1. membership.invited
	err := disp.Handle(ctx, db.OutboxEvent{
		ID:             uuid.New(),
		OrganizationID: pgOrg,
		EventType:      "membership.invited",
		Payload:        []byte(`{"recipient_email":"new@acme.test","recipient_name":"New User","role":"employee","invitation_token":"tok123"}`),
	})
	if err != nil {
		t.Fatalf("handle invite: %v", err)
	}
	if len(sender.sent) != 1 || sender.sent[0].To != "new@acme.test" || !strings.Contains(sender.sent[0].Body, "https://app.orbit.test/accept-invitation?token=tok123") {
		t.Fatalf("unexpected invite email: %+v", sender.sent)
	}

	// 2. leave.requested -> goes to reporting manager
	err = disp.Handle(ctx, db.OutboxEvent{
		ID:             uuid.New(),
		OrganizationID: pgOrg,
		EventType:      "leave.requested",
		Payload:        []byte(`{"leave_request_id":"` + reqID.String() + `","employee_id":"` + empID.String() + `","days":"2.00"}`),
	})
	if err != nil {
		t.Fatalf("handle leave.requested: %v", err)
	}
	if sender.sent[1].To != "priya@acme.test" || !strings.Contains(sender.sent[1].Subject, "Aarav Sharma") {
		t.Fatalf("unexpected leave.requested email: %+v", sender.sent[1])
	}

	// 3. leave.approved -> goes to employee
	err = disp.Handle(ctx, db.OutboxEvent{
		ID:             uuid.New(),
		OrganizationID: pgOrg,
		EventType:      "leave.approved",
		Payload:        []byte(`{"leave_request_id":"` + reqID.String() + `","status":"approved"}`),
	})
	if err != nil {
		t.Fatalf("handle leave.approved: %v", err)
	}
	if sender.sent[2].To != "aarav@acme.test" || !strings.Contains(sender.sent[2].Subject, "approved") {
		t.Fatalf("unexpected leave.approved email: %+v", sender.sent[2])
	}

	// 4. attendance.correction.approved -> goes to employee
	err = disp.Handle(ctx, db.OutboxEvent{
		ID:             uuid.New(),
		OrganizationID: pgOrg,
		EventType:      "attendance.correction.approved",
		Payload:        []byte(`{"correction_id":"` + corrID.String() + `","status":"approved"}`),
	})
	if err != nil {
		t.Fatalf("handle attendance.correction.approved: %v", err)
	}
	if sender.sent[3].To != "aarav@acme.test" || !strings.Contains(sender.sent[3].Body, "2026-03-02") {
		t.Fatalf("unexpected attendance correction email: %+v", sender.sent[3])
	}

	// 5. auth.password_reset_requested (no organization_id required)
	err = disp.Handle(ctx, db.OutboxEvent{
		ID:        uuid.New(),
		EventType: "auth.password_reset_requested",
		Payload:   []byte(`{"recipient_email":"aarav@acme.test","recipient_name":"Aarav Sharma","reset_token":"rst999"}`),
	})
	if err != nil {
		t.Fatalf("handle password reset: %v", err)
	}
	if sender.sent[4].To != "aarav@acme.test" || !strings.Contains(sender.sent[4].Body, "https://app.orbit.test/reset-password?token=rst999") {
		t.Fatalf("unexpected password reset email: %+v", sender.sent[4])
	}

	// Verify FCM push notifications were sent to manager (leave.requested) and employee (leave.approved, attendance.correction.approved)
	if len(pushRec.sent) != 3 || pushRec.sent[0].token != "mgr-fcm-token-123" || pushRec.sent[1].token != "emp-fcm-token-456" {
		t.Fatalf("unexpected push notifications: %+v", pushRec.sent)
	}
}
