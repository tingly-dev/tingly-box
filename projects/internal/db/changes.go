package db

// ChangeHooks hear about writes that open pages show but no thread or project
// event carries, so the server can push them on the event stream instead of
// the pages polling. They run after the write is committed; nil skips one.
type ChangeHooks struct {
	// Bindings: an IM channel binding was added, moved, changed or removed.
	Bindings func()
	// Schedules: a schedule of the project was added, edited or removed, or
	// started or finished a run.
	Schedules func(projectID string)
}

// OnChange sets the hooks. Call it before the store is shared.
func (s *Store) OnChange(h ChangeHooks) { s.hooks = h }

func (s *Store) bindingsChanged() {
	if s.hooks.Bindings != nil {
		s.hooks.Bindings()
	}
}

func (s *Store) schedulesChanged(projectID string) {
	if s.hooks.Schedules != nil && projectID != "" {
		s.hooks.Schedules(projectID)
	}
}

// scheduleChanged is schedulesChanged for a write that only knows the
// schedule's id (a run's lease and outcome).
func (s *Store) scheduleChanged(id string) {
	if s.hooks.Schedules == nil {
		return
	}
	var projectID string
	if s.db.Model(&Schedule{}).Where("id = ?", id).Limit(1).Pluck("project_id", &projectID).Error == nil {
		s.schedulesChanged(projectID)
	}
}
