package db

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// WorkerInput tracks the delivery of one event to a Worker's session: a
// message, a report or a notice it is to take up in a turn of its own
// (.design/worker-loop.md §4.3). Inputs are keyed by the worker's thread; a
// project's coordinator is its main thread. Running is intentionally not
// retried after a crash: the session may already have executed tools before
// the process disappeared.
//
// The table keeps its first name, coordinator_inputs: the coordinator was its
// only user, and renaming a live table buys nothing.
type WorkerInput struct {
	ID        string `gorm:"primaryKey;size:36"`
	ProjectID string `gorm:"size:36;index;not null"`
	ThreadID  string `gorm:"size:36;index;not null;default:''"`
	EventID   string `gorm:"size:36;uniqueIndex;not null"`
	State     string `gorm:"size:20;index;not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (WorkerInput) TableName() string { return "coordinator_inputs" }

// The states of an input.
const (
	InputPending   = "pending"
	InputRunning   = "running"
	InputDone      = "done"
	InputUncertain = "uncertain"
)

// AddWorkerInput saves the visible event and its delivery together, so an
// event never shows without the input that delivers it.
func (s *Store) AddWorkerInput(e *ThreadEvent) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var thread Thread
		if err := tx.Select("id", "project_id").First(&thread, "id = ?", e.ThreadID).Error; err != nil {
			return notFound(err)
		}
		if err := (&Store{db: tx}).AddThreadEvent(e); err != nil {
			return err
		}
		return tx.Create(&WorkerInput{ID: newID(), ProjectID: thread.ProjectID, ThreadID: thread.ID, EventID: e.ID, State: InputPending}).Error
	})
}

// SaveProjectWithWorkerInput saves project settings and the notice that tells
// a worker of them together.
func (s *Store) SaveProjectWithWorkerInput(p *Project, e *ThreadEvent) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(p).Error; err != nil {
			return err
		}
		if e == nil {
			return nil
		}
		return (&Store{db: tx}).AddWorkerInput(e)
	})
}

// WorkersWithInputs lists the threads with inputs waiting or needing recovery.
func (s *Store) WorkersWithInputs() ([]string, error) {
	var ids []string
	err := s.db.Model(&WorkerInput{}).Distinct("thread_id").Where("state IN ?", []string{InputPending, InputUncertain}).Pluck("thread_id", &ids).Error
	return ids, err
}

// PendingWorkerInputs counts the inputs waiting behind the running turn.
func (s *Store) PendingWorkerInputs(threadID string) (int, error) {
	var n int64
	err := s.db.Model(&WorkerInput{}).Where("thread_id = ? AND state = ?", threadID, InputPending).Count(&n).Error
	return int(n), err
}

// PendingWorkerInputEventIDs lists the events still waiting behind the
// running turn, oldest first. The page maps them to the conversation it already
// has, to offer each one a force-insert without fetching the text again.
func (s *Store) PendingWorkerInputEventIDs(threadID string) ([]string, error) {
	ids := []string{}
	err := s.db.Model(&WorkerInput{}).Where("thread_id = ? AND state = ?", threadID, InputPending).
		Order("created_at ASC, rowid ASC").Pluck("event_id", &ids).Error
	return ids, err
}

// PendingWorkerInputByEvent is the pending input for an event, if it is
// still waiting (not claimed, done or uncertain).
func (s *Store) PendingWorkerInputByEvent(threadID, eventID string) (*WorkerInput, error) {
	var input WorkerInput
	err := s.db.Where("thread_id = ? AND event_id = ? AND state = ?", threadID, eventID, InputPending).First(&input).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound(err)
	}
	if err != nil {
		return nil, err
	}
	return &input, nil
}

// CompletePendingWorkerInput marks a waiting input handled without a turn
// of its own: a forced insert wrote it into the running turn. False when it is
// no longer pending (already claimed or handled).
func (s *Store) CompletePendingWorkerInput(threadID, eventID string) (bool, error) {
	res := s.db.Model(&WorkerInput{}).
		Where("thread_id = ? AND event_id = ? AND state = ?", threadID, eventID, InputPending).
		Update("state", InputDone)
	return res.RowsAffected == 1, res.Error
}

// PromoteWorkerInput makes a still-pending input the queue's next one,
// ahead of messages sent before it: the user asked for this one to be answered
// right away. False when it is no longer pending (already claimed or handled).
func (s *Store) PromoteWorkerInput(threadID, eventID string) (bool, error) {
	res := s.db.Model(&WorkerInput{}).
		Where("thread_id = ? AND event_id = ? AND state = ?", threadID, eventID, InputPending).
		// Earlier than any real input, so the queue's oldest-first claim takes it first.
		UpdateColumn("created_at", time.Unix(1, 0))
	return res.RowsAffected == 1, res.Error
}

// SaveWorkerQueue records what waits behind a thread's turn, so it survives
// an app restart (worker-loop.md Q2): the events in eventIDs are pending, in
// that order, and any other input still pending on the thread is done (it
// started a turn, or was taken back). A thread's queue lives in memory while
// the app runs; this is its copy for the next start.
func (s *Store) SaveWorkerQueue(threadID string, eventIDs []string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		left := tx.Model(&WorkerInput{}).Where("thread_id = ? AND state = ?", threadID, InputPending)
		if len(eventIDs) > 0 {
			left = left.Where("event_id NOT IN ?", eventIDs)
		}
		if err := left.Update("state", InputDone).Error; err != nil {
			return err
		}
		if len(eventIDs) == 0 {
			return nil
		}
		var thread Thread
		if err := tx.Select("id", "project_id").First(&thread, "id = ?", threadID).Error; err != nil {
			return notFound(err)
		}
		// The order is the queue's, not the order the messages came in (an
		// interrupt puts its message first): claims read created_at.
		base := time.Now()
		for i, id := range eventIDs {
			at := base.Add(time.Duration(i) * time.Microsecond)
			res := tx.Model(&WorkerInput{}).Where("event_id = ? AND thread_id = ?", id, threadID).
				Updates(map[string]any{"state": InputPending, "created_at": at})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				if err := tx.Create(&WorkerInput{ID: newID(), ProjectID: thread.ProjectID, ThreadID: threadID, EventID: id, State: InputPending, CreatedAt: at}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// UncertainWorkerInput is the oldest input of the thread whose delivery is
// uncertain, or "" when there is none.
func (s *Store) UncertainWorkerInput(threadID string) (string, error) {
	var input WorkerInput
	err := s.db.Where("thread_id = ? AND state = ?", threadID, InputUncertain).Order("created_at ASC, rowid ASC").First(&input).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return input.ID, err
}

// ClaimWorkerInput claims the oldest pending input. A running delivery blocks
// later inputs so they cannot overtake it; an uncertain one does not
// (worker-loop.md Q4): it waits, visible, for the user to retry or skip it,
// and the inputs behind it go on.
func (s *Store) ClaimWorkerInput(threadID string) (*WorkerInput, error) {
	var input WorkerInput
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("thread_id = ? AND state IN ?", threadID, []string{InputPending, InputRunning}).Order("created_at ASC, rowid ASC").First(&input).Error; err != nil {
			return notFound(err)
		}
		if input.State != InputPending {
			return fmt.Errorf("earlier input %s is still running", input.ID)
		}
		res := tx.Model(&WorkerInput{}).Where("id = ? AND state = ?", input.ID, InputPending).Update("state", InputRunning)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("coordinator input was claimed concurrently")
		}
		input.State = InputRunning
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &input, nil
}

// StartWorkerInput claims the pending input of an event for the turn that
// takes it up, and returns its id. ErrNotFound when it is no longer pending
// (handled meanwhile).
func (s *Store) StartWorkerInput(threadID, eventID string) (string, error) {
	var input WorkerInput
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("thread_id = ? AND event_id = ? AND state = ?", threadID, eventID, InputPending).First(&input).Error; err != nil {
			return notFound(err)
		}
		return tx.Model(&WorkerInput{}).Where("id = ?", input.ID).Update("state", InputRunning).Error
	})
	return input.ID, err
}

// FinishWorkerInput records a successful turn, or an ambiguous failure.
func (s *Store) FinishWorkerInput(id string, success bool) error {
	state := InputUncertain
	if success {
		state = InputDone
	}
	res := s.db.Model(&WorkerInput{}).Where("id = ? AND state = ?", id, InputRunning).Update("state", state)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("coordinator input is not running")
	}
	return nil
}

// RequeueWorkerInput puts a claimed input back in line when nothing was
// sent for it, so no effect is unknown and no decision is needed.
func (s *Store) RequeueWorkerInput(id string) error {
	res := s.db.Model(&WorkerInput{}).Where("id = ? AND state = ?", id, InputRunning).Update("state", InputPending)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("coordinator input is not running")
	}
	return nil
}

// RecoverWorkerInputs marks in-flight deliveries as uncertain at startup.
func (s *Store) RecoverWorkerInputs() error {
	return s.db.Model(&WorkerInput{}).Where("state = ?", InputRunning).Update("state", InputUncertain).Error
}

// SkipUncertainWorkerInputs marks the thread's uncertain inputs handled: the
// user went on with a new message instead of retrying them (worker-loop.md
// Q4). Like a skip it assumes nothing about what reached the transcript, so
// the next turn sends the settings again.
func (s *Store) SkipUncertainWorkerInputs(threadID string) (int, error) {
	var n int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&WorkerInput{}).Where("thread_id = ? AND state = ?", threadID, InputUncertain).Update("state", InputDone)
		if res.Error != nil {
			return res.Error
		}
		n = res.RowsAffected
		if n == 0 {
			return nil
		}
		return tx.Where("thread_id = ?", threadID).Delete(&CoordinatorSettingsDelivery{}).Error
	})
	return int(n), err
}

// ResolveWorkerInput records an explicit recovery decision for an
// uncertain delivery. Retrying may repeat side effects and is never automatic.
func (s *Store) ResolveWorkerInput(threadID, id string, retry bool) error {
	state := InputDone
	if retry {
		state = InputPending
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&WorkerInput{}).Where("thread_id = ? AND id = ? AND state = ?", threadID, id, InputUncertain).Update("state", state)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("coordinator input is not uncertain in this project")
		}
		// Older versions could have sent settings in an uncertain notice.
		return tx.Where("thread_id = ?", threadID).Delete(&CoordinatorSettingsDelivery{}).Error
	})
}
