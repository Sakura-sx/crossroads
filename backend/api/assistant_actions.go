package api

// Actions a staff member's assistant asked to do that they approve on the
// site first. An assistant's tool call can't be trusted to mean its owner
// agreed: confirmed_by_user is something the assistant sets, and text it
// reads (a project's description, a report's reason, a profile) can talk it
// into setting it. So a staff tool that changes something (mcp_catalog.go's
// approve) doesn't run. It saves the request it would make and gives back a
// link; its owner, signed in on the site with their own session, sees exactly
// what it is and approves or declines it. Only then is the request made, as
// them, through the same routes, and recorded in the audit log with the
// token that asked.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

const (
	// assistantActionTTL is how long an action waits to be approved.
	assistantActionTTL = 15 * time.Minute
	// maxPendingActions is how many can wait at once per person.
	maxPendingActions = 20
)

func (a *API) actionURL(id int64) string {
	return strings.TrimSuffix(a.PublicURL, "/") + "/assistant-actions/" + strconv.FormatInt(id, 10)
}

// requestApproval saves the request t would make, for its owner to approve.
func (a *API) requestApproval(ctx context.Context, t routeTool, call mcpCall, args map[string]json.RawMessage) map[string]any {
	user, token := auth.User(ctx), auth.Token(ctx)
	waiting, err := a.Queries.CountPendingAssistantActions(ctx, user.ID)
	if err != nil {
		return toolError("Something went wrong on our end.")
	}
	if waiting >= maxPendingActions {
		return toolError("There are already " + strconv.Itoa(maxPendingActions) + " actions waiting for the person to approve. Ask them to approve or decline those first.")
	}
	arguments, err := json.Marshal(args)
	if err != nil {
		return toolError("Something went wrong on our end.")
	}
	var body []byte
	if call.body != nil {
		if body, err = json.Marshal(call.body); err != nil {
			return toolError("Something went wrong on our end.")
		}
	}
	row, err := a.Queries.CreateAssistantAction(ctx, db.CreateAssistantActionParams{
		UserID: user.ID, TokenID: token.ID, Tool: t.tool, Arguments: arguments,
		Method: call.method, Path: call.path, Query: call.query.Encode(), Body: body,
		ExpiresAt: time.Now().Add(assistantActionTTL),
	})
	if err != nil {
		return toolError("Something went wrong on our end.")
	}
	return toolJSON(map[string]any{
		"status":      "waiting_for_approval",
		"action_id":   row.ID,
		"approve_url": a.actionURL(row.ID),
		"expires_at":  row.ExpiresAt,
		"next": "Nothing has happened yet. Send the person approve_url: they check it and approve or decline it on the Crossroads site, within 15 minutes. " +
			"Then call get_assistant_action with this action_id to see how it went. Don't try to approve it yourself, or open the link for them.",
	})
}

type assistantActionJSON struct {
	ID           int64           `json:"id"`
	Tool         string          `json:"tool"`
	Title        string          `json:"title"`
	Description  string          `json:"description"`
	Arguments    json.RawMessage `json:"arguments"`
	TokenName    string          `json:"token_name"`
	Status       string          `json:"status"` // pending, expired, running, done or declined
	CreatedAt    time.Time       `json:"created_at"`
	ExpiresAt    time.Time       `json:"expires_at"`
	DecidedAt    *time.Time      `json:"decided_at"`
	ResultStatus *int32          `json:"result_status"`
	Result       json.RawMessage `json:"result"`
	// Who user_id is, so the person approving can tell.
	UserName string `json:"user_name,omitempty"`
}

func toAssistantActionJSON(action db.AssistantAction, tokenName string) assistantActionJSON {
	out := assistantActionJSON{
		ID: action.ID, Tool: action.Tool, Title: toolTitle(action.Tool), Arguments: action.Arguments,
		TokenName: tokenName, Status: action.Status, CreatedAt: action.CreatedAt, ExpiresAt: action.ExpiresAt,
		DecidedAt: action.DecidedAt, ResultStatus: action.ResultStatus, Result: action.Result,
	}
	if out.Status == "pending" && !action.ExpiresAt.After(time.Now()) {
		out.Status = "expired"
	}
	if t := findTool(action.Tool); t != nil {
		out.Title = t.title
		out.Description = strings.TrimSuffix(t.description, approvalNote)
	}
	return out
}

func findTool(name string) *mcpTool {
	i := slices.IndexFunc(allMCPTools, func(t mcpTool) bool { return t.name == name })
	if i < 0 {
		return nil
	}
	return &allMCPTools[i]
}

// loadAssistantAction is the {actionID} in the path, if it's the signed-in
// person's. Only a session can see or decide one: never an access token.
func (a *API) loadAssistantAction(w http.ResponseWriter, r *http.Request) (db.GetAssistantActionRow, bool) {
	if auth.Token(r.Context()) != nil {
		respond.Error(w, http.StatusForbidden, "Only you can approve what your assistant asks, on the site.")
		return db.GetAssistantActionRow{}, false
	}
	id, ok := idParam(w, r, "actionID")
	if !ok {
		return db.GetAssistantActionRow{}, false
	}
	row, err := a.Queries.GetAssistantAction(r.Context(), db.GetAssistantActionParams{ID: id, UserID: auth.User(r.Context()).ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "There's no such request from your assistant.")
		return row, false
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return row, false
	}
	return row, true
}

// getAssistantAction is GET /api/assistant-actions/{actionID}: what the
// assistant asked to do, for the approval page.
func (a *API) getAssistantAction(w http.ResponseWriter, r *http.Request) {
	row, ok := a.loadAssistantAction(w, r)
	if !ok {
		return
	}
	out := toAssistantActionJSON(row.AssistantAction, row.TokenName)
	var args struct {
		UserID int64 `json:"user_id"`
	}
	if json.Unmarshal(out.Arguments, &args) == nil && args.UserID > 0 {
		if user, err := a.Queries.GetUser(r.Context(), args.UserID); err == nil {
			out.UserName = user.Name
		}
	}
	respond.JSON(w, http.StatusOK, out)
}

// declineAssistantAction is POST /api/assistant-actions/{actionID}/decline.
func (a *API) declineAssistantAction(w http.ResponseWriter, r *http.Request) {
	row, ok := a.loadAssistantAction(w, r)
	if !ok {
		return
	}
	declined, err := a.Queries.DeclineAssistantAction(r.Context(), db.DeclineAssistantActionParams{ID: row.AssistantAction.ID, UserID: row.AssistantAction.UserID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if declined == 0 {
		respond.Error(w, http.StatusConflict, "This was already decided, or it expired.")
		return
	}
	a.respondAction(w, r, row.AssistantAction.ID, row.TokenName)
}

// approveAssistantAction is POST /api/assistant-actions/{actionID}/approve:
// makes the request, once, as the person, if their assistant's token still
// works and they can still do it.
func (a *API) approveAssistantAction(w http.ResponseWriter, r *http.Request) {
	row, ok := a.loadAssistantAction(w, r)
	if !ok {
		return
	}
	user := auth.User(r.Context())
	token, err := a.Queries.GetLiveAccessToken(r.Context(), db.GetLiveAccessTokenParams{ID: row.AssistantAction.TokenID, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusConflict, "The assistant's access token was revoked or has expired, so this can't run.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	tool := findTool(row.AssistantAction.Tool)
	if tool == nil || !slices.Contains(token.Scopes, tool.scope) || !auth.ScopeAllowed(user.Role, tool.scope) {
		respond.Error(w, http.StatusForbidden, "You can't do this any more.")
		return
	}
	action, err := a.Queries.StartAssistantAction(r.Context(), db.StartAssistantActionParams{ID: row.AssistantAction.ID, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusConflict, "This was already decided, or it expired. Ask your assistant to try again.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	query, _ := url.ParseQuery(action.Query)
	var body any
	if action.Body != nil {
		body = json.RawMessage(action.Body)
	}
	// As the person, with the token that asked, so the audit log says both.
	// Not cancelled if they close the tab: it's started, so it finishes.
	ctx := auth.WithToken(context.WithoutCancel(r.Context()), &token)
	ctx = context.WithValue(ctx, mcpCallerKey{}, callerOf(r))
	status, out, contentType := a.mcpRequest(ctx, action.Method, action.Path, query, body)
	var result []byte
	switch {
	case status >= 400:
		result, _ = json.Marshal(map[string]string{"error": errorMessage(status, out)})
	case strings.HasPrefix(contentType, "application/json") && json.Valid(out):
		result = out
	}
	// The request was made: record how it went even if the person has gone.
	status32 := int32(status)
	if err := a.Queries.FinishAssistantAction(context.WithoutCancel(r.Context()), db.FinishAssistantActionParams{ID: action.ID, ResultStatus: &status32, Result: result}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	a.respondAction(w, r, action.ID, row.TokenName)
}

func (a *API) respondAction(w http.ResponseWriter, r *http.Request, id int64, tokenName string) {
	row, err := a.Queries.GetAssistantAction(r.Context(), db.GetAssistantActionParams{ID: id, UserID: auth.User(r.Context()).ID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toAssistantActionJSON(row.AssistantAction, tokenName))
}

// callerOf is where a request came from, for the audit log rows of the
// requests made for it.
func callerOf(r *http.Request) mcpCaller {
	return mcpCaller{
		remoteAddr: r.RemoteAddr,
		header: http.Header{
			"Cf-Connecting-Ip": r.Header.Values("CF-Connecting-IP"),
			"X-Forwarded-For":  r.Header.Values("X-Forwarded-For"),
			"User-Agent":       r.Header.Values("User-Agent"),
		},
	}
}

// getAssistantActionTool is the get_assistant_action tool: how an action the
// assistant asked for went.
var getAssistantActionTool = mcpTool{
	name: "get_assistant_action", title: "Check a request waiting for approval", scope: auth.ScopeRead, readOnly: true,
	description: "Whether the person approved an action a staff tool asked them to (by its action_id), and how it went.",
	schema:      objectSchema(map[string]any{"action_id": map[string]any{"type": "integer", "minimum": 1}}, "action_id"),
	run: func(ctx context.Context, a *API, args json.RawMessage) map[string]any {
		var in struct {
			ActionID int64 `json:"action_id"`
		}
		if msg := strictArgs(args, &in); msg != "" {
			return toolError(msg)
		}
		row, err := a.Queries.GetAssistantAction(ctx, db.GetAssistantActionParams{ID: in.ActionID, UserID: auth.User(ctx).ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return toolError("There's no such action.")
		}
		if err != nil {
			return toolError("Something went wrong on our end.")
		}
		action := toAssistantActionJSON(row.AssistantAction, row.TokenName)
		out := map[string]any{"status": action.Status, "tool": action.Tool}
		switch action.Status {
		case "pending":
			out["approve_url"] = a.actionURL(action.ID)
			out["expires_at"] = action.ExpiresAt
		case "done":
			if action.ResultStatus != nil && *action.ResultStatus >= 400 {
				return toolError("The person approved it, but it didn't work: " + errorMessage(int(*action.ResultStatus), action.Result))
			}
			var result any
			if len(action.Result) > 0 {
				_ = json.Unmarshal(action.Result, &result)
			}
			out["result"] = mcpRedact(result)
		}
		return toolJSON(out)
	},
}
