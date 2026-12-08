package im

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/JORDYNing/KnowBase/internal/event"
	"github.com/JORDYNing/KnowBase/internal/logger"
	"github.com/JORDYNing/KnowBase/internal/types"
)

type fullOutputFallbackKey struct{}
type fullOutputFallbackConfig struct {
	modelID        string
	primaryTimeout time.Duration
	exitGrace      time.Duration
}

func withFullOutputFallback(ctx context.Context) context.Context {
	modelID := strings.TrimSpace(os.Getenv("IM_FALLBACK_MODEL_ID"))
	if modelID == "" {
		return ctx
	}
	return context.WithValue(ctx, fullOutputFallbackKey{}, fullOutputFallbackConfig{
		modelID: modelID, primaryTimeout: 90 * time.Second, exitGrace: 5 * time.Second,
	})
}

// runFullOutputAgent isolates each attempt's events and reuses the same persisted
// user/assistant pair. A timed-out attempt must exit before another can acquire
// the session. Tool actions already executed by the primary are not rolled back.
func (s *Service) runFullOutputAgent(ctx context.Context, req *types.QARequest, target *event.EventBus, cfg fullOutputFallbackConfig) error {
	primaryCtx, cancel := context.WithTimeout(ctx, cfg.primaryTimeout)
	events, err, exited := s.runFullOutputAgentAttempt(primaryCtx, req, cfg.exitGrace)
	timedOut := errors.Is(primaryCtx.Err(), context.DeadlineExceeded)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if timedOut {
		if !exited {
			return fmt.Errorf("primary model did not stop after timeout: %w", context.DeadlineExceeded)
		}
		fallback := *req
		fallback.SummaryModelID = cfg.modelID
		if req.CustomAgent != nil {
			agentCopy := *req.CustomAgent
			agentCopy.Config.ModelID = cfg.modelID
			fallback.CustomAgent = &agentCopy
		}
		logger.Warnf(ctx, "[IM] Primary model timed out; retrying full output with configured fallback model")
		events, err, _ = s.runFullOutputAgentAttempt(ctx, &fallback, cfg.exitGrace)
	}
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, evt := range events {
		if err := target.Emit(ctx, evt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) runFullOutputAgentAttempt(ctx context.Context, req *types.QARequest, grace time.Duration) ([]event.Event, error, bool) {
	bus := event.NewEventBus()
	var mu sync.Mutex
	var events []event.Event
	var eventErr error
	active := true
	for _, kind := range []event.EventType{event.EventAgentFinalAnswer, event.EventAgentReferences, event.EventAgentComplete, event.EventMCPOAuthRequired, event.EventError} {
		bus.On(kind, func(_ context.Context, evt event.Event) error {
			mu.Lock()
			defer mu.Unlock()
			if !active || ctx.Err() != nil {
				return nil
			}
			if evt.Type == event.EventError {
				if data, ok := evt.Data.(event.ErrorData); ok {
					eventErr = fmt.Errorf("QA pipeline error: %s", data.Error)
				}
			} else {
				events = append(events, evt)
			}
			return nil
		})
	}
	done := make(chan error, 1)
	go func() { done <- s.sessionService.AgentQA(ctx, req, bus) }()
	var callErr error
	exited := false
	select {
	case callErr = <-done:
		exited = true
	case <-ctx.Done():
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-done:
			exited = true
		case <-timer.C:
		}
	}
	mu.Lock()
	defer mu.Unlock()
	active = false
	if ctx.Err() != nil {
		return nil, ctx.Err(), exited
	}
	if callErr != nil {
		return nil, callErr, exited
	}
	if eventErr != nil {
		return nil, eventErr, exited
	}
	return append([]event.Event(nil), events...), nil, exited
}
