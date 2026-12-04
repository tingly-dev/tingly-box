package project

import (
	"errors"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// RunSchedule posts a due schedule's prompt to its project's coordinator, as
// a user message whose source is the schedule. A coordinator already working
// queues it behind the running turn (the coordinator drains its queue in
// order); that counts as accepted. A paused or archived project is skipped
// with the reason, because Post refuses it.
func (s *Service) RunSchedule(sc *db.Schedule) ScheduleResult {
	if s.Coordinator == nil {
		return ScheduleResult{Status: db.ScheduleFailed, Error: "coordinator is unavailable"}
	}
	p, err := s.Store.GetProject(sc.ProjectID)
	if err != nil {
		return ScheduleResult{Status: db.ScheduleSkipped, Error: "project no longer exists"}
	}
	if p.Type == db.ProjectFolder {
		return ScheduleResult{Status: db.ScheduleSkipped, Error: "a folder has no coordinator"}
	}
	if p.ArchivedAt != nil {
		return ScheduleResult{Status: db.ScheduleSkipped, Error: "project is archived"}
	}
	if p.Paused {
		return ScheduleResult{Status: db.ScheduleSkipped, Error: "project is paused"}
	}
	if _, err := s.Coordinator.Post(sc.ProjectID, sc.Prompt, nil, Source{Kind: db.SourceSchedule, Ref: sc.ID}); err != nil {
		if errors.Is(err, ErrArchived) || errors.Is(err, ErrPaused) {
			return ScheduleResult{Status: db.ScheduleSkipped, Error: err.Error()}
		}
		return ScheduleResult{Status: db.ScheduleFailed, Error: err.Error()}
	}
	return ScheduleResult{Status: db.ScheduleOK}
}
