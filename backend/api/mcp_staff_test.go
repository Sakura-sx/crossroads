package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/audit"
	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
)

// toolNames is what tools/list shows token.
func (e *mcpEnv) toolNames(t *testing.T, token string) []string {
	t.Helper()
	var list struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(e.rpc(t, token, "tools/list", nil).Result, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestStaffTokens(t *testing.T) {
	e := newMCPEnv(t)
	participant := e.newUser(t, "UPART")
	reviewer := e.newReviewer(t)
	admin := e.newAdmin(t)
	superadmin := e.newSuperadmin(t)

	make := func(user *db.User, want int, scopes []string, days int) createdToken {
		t.Helper()
		var out createdToken
		body := map[string]any{"name": "Claude Code", "scopes": scopes}
		if days != 0 {
			body["expires_in_days"] = days
		}
		e.mustCall(t, user, want, "POST", "/api/access-tokens", body, &out)
		return out
	}
	// Staff scopes only for people with the role.
	make(participant, http.StatusForbidden, []string{"review:read"}, 0)
	make(participant, http.StatusForbidden, []string{"admin:read"}, 0)
	make(reviewer, http.StatusForbidden, []string{"admin:read"}, 0)
	make(admin, http.StatusForbidden, []string{"superadmin"}, 0)
	// Writing brings reading with it, and staff tokens are short-lived.
	got := make(admin, http.StatusCreated, []string{"admin:payouts", "review:write"}, 0)
	if strings.Join(got.Scopes, " ") != "projects:read review:read review:write admin:read admin:payouts" {
		t.Errorf("scopes %v", got.Scopes)
	}
	var expires time.Time
	if err := e.pool.QueryRow(context.Background(), "select expires_at from access_tokens where id = $1", got.ID).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if d := time.Until(expires); d < 6*24*time.Hour || d > 7*24*time.Hour {
		t.Errorf("a staff token lasts %v", d)
	}
	make(admin, http.StatusUnprocessableEntity, []string{"admin:read"}, 30)
	make(superadmin, http.StatusCreated, []string{"superadmin", "admin:write"}, 1)
	// Account scopes are anyone's.
	got = make(participant, http.StatusCreated, []string{"shop:buy", "account:write"}, 90)
	if strings.Join(got.Scopes, " ") != "projects:read account:read account:write shop:buy" {
		t.Errorf("scopes %v", got.Scopes)
	}

	// Settings only offers what someone's role allows.
	var list struct {
		Scopes    []string `json:"scopes"`
		StaffDays int      `json:"staff_days"`
	}
	e.mustCall(t, participant, http.StatusOK, "GET", "/api/access-tokens", nil, &list)
	if slices.Contains(list.Scopes, "admin:read") || !slices.Contains(list.Scopes, "shop:buy") || list.StaffDays != 7 {
		t.Errorf("participant is offered %v", list)
	}
	e.mustCall(t, admin, http.StatusOK, "GET", "/api/access-tokens", nil, &list)
	if !slices.Contains(list.Scopes, "admin:payouts") || slices.Contains(list.Scopes, "superadmin") {
		t.Errorf("admin is offered %v", list.Scopes)
	}
}

func TestMCPStaffTools(t *testing.T) {
	e := newMCPEnv(t)
	admin := e.newAdmin(t)
	reviewer := e.newReviewer(t)
	participant := e.newUser(t, "UPART")

	readOnly := e.newToken(t, admin, "admin:read")
	names := e.toolNames(t, readOnly)
	if !slices.Contains(names, "admin_list_users") || slices.Contains(names, "admin_adjust_tickets") ||
		slices.Contains(names, "review_list_queue") || !slices.Contains(names, "list_projects") {
		t.Errorf("admin:read lists %v", names)
	}
	if text, isErr := e.tool(t, readOnly, "admin_adjust_tickets", map[string]any{"user_id": participant.ID, "amount": 5, "note": "x", "confirmed_by_user": true}); !isErr || !strings.Contains(text, "admin:write") {
		t.Errorf("adjusting without the scope: %s", text)
	}

	// Emails don't go to assistants, wherever they are.
	text, isErr := e.tool(t, readOnly, "admin_list_users", map[string]any{"q": "Test"})
	if isErr || strings.Contains(text, "@example.com") || !strings.Contains(text, "(hidden from assistants)") {
		t.Errorf("admin_list_users: %s", text)
	}

	write := e.newToken(t, admin, "admin:write")
	// Arguments are checked before anything happens.
	for _, args := range []map[string]any{
		{"user_id": participant.ID, "amount": 5, "note": "thanks"},                                       // not confirmed
		{"user_id": participant.ID, "amount": 5, "note": "thanks", "confirmed_by_user": false},           // not confirmed
		{"user_id": participant.ID, "amount": 5, "confirmed_by_user": true},                              // no note
		{"user_id": 0, "amount": 5, "note": "thanks", "confirmed_by_user": true},                         // no such id
		{"user_id": participant.ID, "amount": 5, "note": "thanks", "confirmed_by_user": true, "x": true}, // unknown
	} {
		if text, isErr := e.tool(t, write, "admin_adjust_tickets", args); !isErr {
			t.Errorf("%v went through: %s", args, text)
		}
	}
	if stamps := e.stampsOf(t, participant.ID); stamps != 0 {
		t.Fatalf("tickets changed to %d before anyone confirmed", stamps)
	}
	if text, isErr := e.tool(t, write, "admin_adjust_tickets", map[string]any{"user_id": participant.ID, "amount": 5, "note": "thanks", "confirmed_by_user": true}); isErr {
		t.Fatalf("adjusting: %s", text)
	}
	if stamps := e.stampsOf(t, participant.ID); stamps != 5 {
		t.Errorf("tickets %d", stamps)
	}
	// A body that isn't an object goes in its own argument.
	if text, isErr := e.tool(t, write, "admin_set_box_drops", map[string]any{"box_type_id": 999999, "drops": []any{}, "confirmed_by_user": true}); !isErr || strings.Contains(text, "doesn't take") {
		t.Errorf("drops for no box: %s", text)
	}

	// Someone who stops being an admin stops being one through their tokens.
	if _, err := e.pool.Exec(context.Background(), "update users set role = 'participant' where id = $1", admin.ID); err != nil {
		t.Fatal(err)
	}
	if names := e.toolNames(t, write); slices.Contains(names, "admin_list_users") {
		t.Errorf("a former admin's token lists %v", names)
	}
	if text, isErr := e.tool(t, write, "admin_list_users", map[string]any{}); !isErr || !strings.Contains(text, "role") {
		t.Errorf("a former admin listed users: %s", text)
	}

	// A token that somehow has a scope its owner's role doesn't allow can't use
	// it, and the route's own role check is still there behind it.
	sneaky := e.newToken(t, participant)
	if _, err := e.pool.Exec(context.Background(), "update access_tokens set scopes = '{projects:read,admin:read,admin:write,review:read,superadmin}' where user_id = $1", participant.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"admin_list_users", "review_list_queue", "superadmin_get_audit_log"} {
		if text, isErr := e.tool(t, sneaky, name, map[string]any{}); !isErr {
			t.Errorf("a participant used %s: %s", name, text)
		}
	}

	// A reviewer's tools are a reviewer's.
	review := e.newToken(t, reviewer, "review:write")
	names = e.toolNames(t, review)
	if !slices.Contains(names, "review_list_queue") || !slices.Contains(names, "review_decide") || slices.Contains(names, "admin_list_users") {
		t.Errorf("review:write lists %v", names)
	}
	if text, isErr := e.tool(t, review, "review_list_queue", map[string]any{"stage": "review"}); isErr {
		t.Errorf("queue: %s", text)
	}
	if text, isErr := e.tool(t, review, "review_get_ship", map[string]any{"submission_id": 999999}); !isErr {
		t.Errorf("a ship that isn't there: %s", text)
	}
}

func TestMCPAccountTools(t *testing.T) {
	e := newMCPEnv(t)
	user := e.newUser(t, "UACCOUNT")
	reader := e.newToken(t, user, "account:read")
	for _, name := range []string{"list_shop_items", "list_my_orders", "get_event_poll", "list_people"} {
		if text, isErr := e.tool(t, reader, name, map[string]any{}); isErr {
			t.Errorf("%s: %s", name, text)
		}
	}
	if names := e.toolNames(t, reader); slices.Contains(names, "buy_shop_item") || slices.Contains(names, "update_my_settings") {
		t.Errorf("account:read lists %v", names)
	}
	writer := e.newToken(t, user, "account:write")
	if text, isErr := e.tool(t, writer, "update_my_settings", map[string]any{"name": "Orpheus"}); isErr || !strings.Contains(text, "Orpheus") {
		t.Errorf("renaming: %s", text)
	}
	if text, isErr := e.tool(t, writer, "update_my_settings", map[string]any{"name": 5}); !isErr {
		t.Errorf("a number as a name: %s", text)
	}
}

// What a tool changes is in the audit log as the request it made, naming the
// token; the call to the MCP server itself isn't.
func TestMCPAudit(t *testing.T) {
	base := newEnv(t)
	requests := &audit.Requests{Queries: base.queries}
	base.api.Audit = requests.Record
	a := &auth.Auth{Queries: base.queries}
	r := chi.NewRouter()
	r.Use(a.LoadAccessToken, requests.Record)
	r.Mount("/", base.router)
	e := &mcpEnv{env: base, router: r}

	admin := e.newAdmin(t)
	superadmin := e.newSuperadmin(t)
	user := e.newUser(t, "UAUDITED")
	token := e.newToken(t, admin, "admin:write")
	var tokenID int64
	if err := e.pool.QueryRow(context.Background(), "select id from access_tokens where user_id = $1", admin.ID).Scan(&tokenID); err != nil {
		t.Fatal(err)
	}
	e.rpc(t, token, "initialize", map[string]any{})
	e.rpc(t, token, "tools/list", nil)
	if text, isErr := e.tool(t, token, "admin_adjust_tickets", map[string]any{"user_id": user.ID, "amount": 7, "note": "audit me", "confirmed_by_user": true}); isErr {
		t.Fatal(text)
	}
	var rows []auditEvent
	for _, ev := range e.auditLog(t, superadmin, "?kind=request") {
		if ev.ActorID != nil && *ev.ActorID == admin.ID {
			rows = append(rows, ev)
		}
	}
	if len(rows) != 1 {
		t.Fatalf("audit rows %+v", rows)
	}
	d := rows[0].Details
	tok, _ := d["access_token"].(map[string]any)
	if d["route"] != "/api/admin/users/{userID}/stamp-adjustments" || tok == nil || tok["id"] != float64(tokenID) || tok["name"] != "Claude Code" ||
		rows[0].UserID == nil || *rows[0].UserID != user.ID {
		t.Errorf("audit row %+v", rows[0])
	}

	// The superadmin's assistant reads the log without IPs or user agents.
	reader := e.newToken(t, superadmin, "superadmin")
	text, isErr := e.tool(t, reader, "superadmin_get_audit_log", map[string]any{"kind": "request", "limit": 5})
	if isErr || !strings.Contains(text, "stamp-adjustments") || strings.Contains(text, `"ip": "`+"1") || !strings.Contains(text, "(hidden from assistants)") {
		t.Errorf("audit log through the tool: %s", text)
	}
}

func (e *env) stampsOf(t *testing.T, userID int64) int64 {
	t.Helper()
	var stamps int64
	if err := e.pool.QueryRow(context.Background(), "select stamps from users where id = $1", userID).Scan(&stamps); err != nil {
		t.Fatal(err)
	}
	return stamps
}
