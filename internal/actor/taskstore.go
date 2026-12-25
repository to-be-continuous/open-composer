package actor

import (
	"fmt"
	"slices"
	"time"

	"ergo.services/ergo/act"
	"ergo.services/ergo/gen"
)

type taskStoreActor struct {
	act.Actor

	limit   int
	counter uint64
	records []TaskRecord
}

type taskStoreInit struct {
	limit int
}

func newTaskStoreActor() gen.ProcessBehavior {
	return &taskStoreActor{}
}

func (s *taskStoreActor) Init(args ...any) error {
	limit := maxStoredTasks
	if len(args) == 1 {
		cfg, ok := args[0].(taskStoreInit)
		if !ok {
			return ErrInvalidActorArgs
		}
		if cfg.limit > 0 {
			limit = cfg.limit
		}
	}

	s.limit = limit
	s.records = make([]TaskRecord, 0, limit)
	return nil
}

func (s *taskStoreActor) HandleCall(_ gen.PID, _ gen.Ref, request any) (any, error) {
	switch req := request.(type) {
	case recordTaskReq:
		rec := s.storeRecord(req.Record)
		return recordTaskResp{Record: rec}, nil

	case listTasksReq:
		limit := req.Limit
		if limit <= 0 || limit > len(s.records) {
			limit = len(s.records)
		}
		out := make([]TaskRecord, 0, limit)
		for i := len(s.records) - 1; i >= len(s.records)-limit; i-- {
			out = append(out, s.records[i])
		}
		return listTasksResp{Tasks: slices.Clip(out)}, nil

	case getTaskReq:
		for _, rec := range slices.Backward(s.records) {
			if rec.ID == req.ID {
				return getTaskResp{Record: rec, Found: true}, nil
			}
		}
		return getTaskResp{Found: false}, nil

	case cancelTaskReq:
		for i := range slices.Backward(s.records) {
			if s.records[i].ID == req.ID {
				s.records[i].State = "canceled"
				return cancelTaskResp{Found: true}, nil
			}
		}
		return cancelTaskResp{Found: false}, nil

	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedRequest, request)
	}
}

func (s *taskStoreActor) storeRecord(rec TaskRecord) TaskRecord {
	if rec.ID == "" {
		s.counter++
		rec.ID = fmt.Sprintf("task-%04d", s.counter)
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	if rec.State == "" {
		rec.State = "completed"
	}

	for i := range s.records {
		if s.records[i].ID == rec.ID {
			s.records[i] = rec
			return rec
		}
	}

	if len(s.records) >= s.limit {
		copy(s.records, s.records[1:])
		s.records[len(s.records)-1] = rec
		return rec
	}

	s.records = append(s.records, rec)
	return rec
}
