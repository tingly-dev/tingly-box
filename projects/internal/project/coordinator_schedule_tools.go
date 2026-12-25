package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// scheduleTools are the coordinator's schedule tools: list, create and update.
// There is deliberately no delete tool: removing an entry stays a human action
// in the settings card. All three are coordinator-only, so a worker thread's
// session never sees them (see tool_server.go's CoordinatorOnly filter).
func (c *Coordinator) scheduleTools() []Tool {
	create := map[string]any{
		"prompt":   strProp(fmt.Sprintf("Message sent to the coordinator at the scheduled time (max %d characters).", MaxSchedulePrompt)),
		"cron":     strProp("Standard 5-field cron: minute hour day-of-month month day-of-week."),
		"timezone": strProp("IANA zone the cron is read in, e.g. Asia/Shanghai. Required; never guess."),
		"enabled":  map[string]any{"type": "boolean", "description": "Optional; default true."},
	}
	update := map[string]any{
		"id":       strProp("Schedule id (full, or its 8-character prefix) from schedule_list."),
		"version":  map[string]any{"type": "integer", "description": "The version from schedule_list; a stale one is refused."},
		"prompt":   strProp("Optional. New message."),
		"cron":     strProp("Optional. New 5-field cron."),
		"timezone": strProp("Optional. New IANA zone; never empty."),
		"enabled":  map[string]any{"type": "boolean", "description": "Optional. The on/off switch."},
	}
	return []Tool{
		{Name: "schedule_list", CoordinatorOnly: true, ReadOnly: true, Strict: true,
			Description: "List this project's scheduled prompts: id, cron, timezone, prompt summary, enabled and next run.",
			Handle:      scheduleTool(c.listSchedulesTool)},
		{Name: "schedule_create", CoordinatorOnly: true, Strict: true,
			Description: "Create a scheduled prompt sent to this coordinator at the cron times, in the given timezone. Only when the user asks. No tool deletes one; the user does that in project settings.",
			Properties:  create, Required: []string{"prompt", "cron", "timezone"}, Handle: scheduleTool(c.createScheduleTool)},
		{Name: "schedule_update", CoordinatorOnly: true, Strict: true,
			Description: "Change a scheduled prompt's message, cron, timezone or enabled switch. Pass the id and version from schedule_list. There is no delete.",
			Properties:  update, Required: []string{"id", "version"}, Handle: scheduleTool(c.updateScheduleTool)},
	}
}

// scheduleTool adapts a handler that needs the turn's origin (for permission
// and audit) to the MCP call shape.
func scheduleTool[T any](fn func(ctx context.Context, p *db.Project, origin ToolOrigin, in T) (string, error)) func(context.Context, ToolCall) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, call ToolCall) (*mcp.CallToolResult, error) {
		var in T
		if err := json.Unmarshal(call.Input, &in); err != nil {
			return textResult("invalid input: "+err.Error(), true), nil
		}
		out, err := fn(ctx, call.Project, call.Origin, in)
		if err != nil {
			return textResult(err.Error(), true), nil
		}
		return textResult(out, false), nil
	}
}

// checkScheduleWrite enforces who may change schedules: the local web (a user
// turn), a schedule's own update from the coordinator's turn, and an IM chat
// where a group sender is privileged. A turn started by a thread report or a
// system notice is refused even though the coordinator runs it, so a tool
// response or repository content cannot talk the model into adding a schedule.
// An IM group whose sender role cannot be determined fails closed.
func checkScheduleWrite(origin ToolOrigin) error {
	user := origin.EventKind == "" || origin.EventKind == db.EvUser
	switch origin.Kind {
	case "": // the local web
		if user {
			return nil
		}
	case db.SourceSchedule:
		if user {
			return nil
		}
	case db.SourceIM:
		if user && (!origin.Group || origin.Role == db.SourceRolePrivileged) {
			return nil
		}
	}
	logrus.WithFields(logrus.Fields{
		"event": "project.schedule.denied", "kind": origin.Kind, "event_kind": origin.EventKind,
		"platform": origin.Platform, "chat_id": origin.ChatID, "actor": origin.Actor,
		"role": origin.Role, "source": origin.EventID,
	}).Warn("schedule write denied for this turn's origin")
	return errors.New("schedules can only be changed by the user (web or a direct chat), a privileged operator in a group chat, or a schedule's own turn; this turn cannot change them")
}

// scheduleAudit is the audit label stored on an edit and logged with it: who
// acted and in which conversation.
func scheduleAudit(origin ToolOrigin) string {
	if origin.Kind == db.SourceIM {
		actor := origin.Actor
		if strings.TrimSpace(actor) == "" {
			actor = "unknown"
		}
		return fmt.Sprintf("im:%s/%s actor:%s source:%s", origin.Platform, origin.ChatID, actor, utils.Short(origin.EventID))
	}
	kind := origin.Kind
	if kind == "" {
		kind = "web"
	}
	return fmt.Sprintf("%s coordinator session:%s source:%s", kind, utils.Short(origin.SessionID), utils.Short(origin.EventID))
}

// resolveSchedule finds a schedule by full id or an unambiguous prefix.
func (c *Coordinator) resolveSchedule(projectID, ref string) (*db.Schedule, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("id is required")
	}
	all, err := c.store.ListSchedules(projectID)
	if err != nil {
		return nil, err
	}
	var found *db.Schedule
	for i := range all {
		if all[i].ID == ref {
			return &all[i], nil
		}
		if strings.HasPrefix(all[i].ID, ref) {
			if found != nil {
				return nil, fmt.Errorf("schedule id %q matches more than one entry; use more characters", ref)
			}
			found = &all[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("no schedule %q in this project", ref)
	}
	return found, nil
}

// humanScheduleRun is a run time as a person reads it in the entry's zone.
func humanScheduleRun(t time.Time, timezone string) string {
	loc, err := LoadScheduleLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("Mon Jan 2, 2006 15:04 MST")
}

// scheduleLine renders one entry for schedule_list.
func scheduleLine(sc *db.Schedule) string {
	state := "enabled"
	next := "none"
	if !sc.Enabled {
		state = "paused"
	} else if sc.NextRunAt != nil {
		next = humanScheduleRun(*sc.NextRunAt, sc.Timezone) + " (" + sc.NextRunAt.UTC().Format(time.RFC3339) + ")"
	}
	prompt := utils.Clip(strings.ReplaceAll(sc.Prompt, "\n", " "), 120)
	return fmt.Sprintf("- %s %s cron=%q timezone=%s next=%s version=%d prompt=%q",
		utils.Short(sc.ID), state, sc.Cron, sc.Timezone, next, sc.Version, prompt)
}

func (c *Coordinator) listSchedulesTool(_ context.Context, p *db.Project, _ ToolOrigin, _ struct{}) (string, error) {
	all, err := c.store.ListSchedules(p.ID)
	if err != nil {
		return "", err
	}
	if len(all) == 0 {
		return "no scheduled prompts in this project", nil
	}
	lines := make([]string, 0, len(all))
	for i := range all {
		lines = append(lines, scheduleLine(&all[i]))
	}
	return fmt.Sprintf("%d scheduled prompt(s):\n%s", len(all), strings.Join(lines, "\n")), nil
}

func (c *Coordinator) createScheduleTool(_ context.Context, p *db.Project, origin ToolOrigin, in struct {
	Prompt   string
	Cron     string
	Timezone string
	Enabled  *bool
}) (string, error) {
	if err := checkScheduleWrite(origin); err != nil {
		return "", err
	}
	now := time.Now()
	tz, next, err := ValidateScheduleWrite(in.Prompt, in.Cron, in.Timezone, now)
	if err != nil {
		return "", err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	actor := scheduleAudit(origin)
	sc := &db.Schedule{
		ProjectID: p.ID,
		Prompt:    strings.TrimSpace(in.Prompt),
		Cron:      strings.TrimSpace(in.Cron),
		Timezone:  tz,
		Enabled:   enabled,
		NextRunAt: &next,
		CreatedBy: actor,
		UpdatedBy: actor,
	}
	if err := c.store.CreateSchedule(sc, MaxSchedulesPerProject); err != nil {
		if errors.Is(err, db.ErrScheduleLimit) {
			return "", fmt.Errorf("this project already has %d schedules (the limit); delete one in project settings first", MaxSchedulesPerProject)
		}
		return "", err
	}
	logrus.WithFields(logrus.Fields{
		"event": "project.schedule.created", "project": p.ID, "schedule": sc.ID,
		"actor": actor, "source": origin.EventID, "session": origin.SessionID,
	}).Info("schedule created by coordinator tool")
	state := "enabled"
	if !enabled {
		state = "paused"
	}
	return fmt.Sprintf("created schedule %s (version %d, %s); next run %s %s (%s)",
		sc.ID, sc.Version, state, humanScheduleRun(next, tz), tz, next.UTC().Format(time.RFC3339)), nil
}

func (c *Coordinator) updateScheduleTool(_ context.Context, p *db.Project, origin ToolOrigin, in struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Prompt   *string
	Cron     *string
	Timezone *string
	Enabled  *bool
}) (string, error) {
	if err := checkScheduleWrite(origin); err != nil {
		return "", err
	}
	if in.Version <= 0 {
		return "", errors.New("version is required: read it from schedule_list so you do not overwrite a newer edit")
	}
	sc, err := c.resolveSchedule(p.ID, in.ID)
	if err != nil {
		return "", err
	}
	if sc.Version != in.Version {
		return "", fmt.Errorf("schedule %s changed since version %d (now version %d); call schedule_list again and reapply the change",
			utils.Short(sc.ID), in.Version, sc.Version)
	}
	prompt, expr, tz := sc.Prompt, sc.Cron, sc.Timezone
	if in.Prompt != nil {
		prompt = *in.Prompt
	}
	if in.Cron != nil {
		expr = *in.Cron
	}
	if in.Timezone != nil {
		tz = *in.Timezone
	}
	now := time.Now()
	tz, next, err := ValidateScheduleWrite(prompt, expr, tz, now)
	if err != nil {
		return "", err
	}
	sc.Prompt = strings.TrimSpace(prompt)
	sc.Cron = strings.TrimSpace(expr)
	sc.Timezone = tz
	sc.NextRunAt = &next
	if in.Enabled != nil {
		sc.Enabled = *in.Enabled
	}
	sc.UpdatedBy = scheduleAudit(origin)
	if err := c.store.UpdateSchedule(sc, in.Version); err != nil {
		if errors.Is(err, db.ErrVersionConflict) {
			return "", fmt.Errorf("schedule %s changed while this update was prepared; call schedule_list again", utils.Short(sc.ID))
		}
		return "", err
	}
	logrus.WithFields(logrus.Fields{
		"event": "project.schedule.updated", "project": p.ID, "schedule": sc.ID,
		"actor": sc.UpdatedBy, "source": origin.EventID, "session": origin.SessionID,
	}).Info("schedule updated by coordinator tool")
	state := "enabled"
	if !sc.Enabled {
		state = "paused"
	}
	return fmt.Sprintf("updated schedule %s (version %d, %s); next run %s %s (%s)",
		sc.ID, sc.Version+1, state, humanScheduleRun(next, tz), tz, next.UTC().Format(time.RFC3339)), nil
}
