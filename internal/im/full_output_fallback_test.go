package im

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JORDYNing/KnowBase/internal/event"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/JORDYNing/KnowBase/internal/types/interfaces"
)

type fallbackSessionService struct {
	interfaces.SessionService
	run func(context.Context, *types.QARequest, *event.EventBus) error
}

func (s *fallbackSessionService) AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	return s.run(ctx, req, bus)
}

type fallbackMessages struct {
	fullOutputMessageService
	muCreate sync.Mutex
	roles    []string
}

func (s *fallbackMessages) CreateMessage(ctx context.Context, msg *types.Message) (*types.Message, error) {
	s.muCreate.Lock()
	s.roles = append(s.roles, msg.Role)
	s.muCreate.Unlock()
	return s.fullOutputMessageService.CreateMessage(ctx, msg)
}
func fallbackAnswer(ctx context.Context, bus *event.EventBus, answer string) error {
	if err := bus.Emit(ctx, event.Event{Type: event.EventAgentFinalAnswer, Data: event.AgentFinalAnswerData{Content: answer, Done: true}}); err != nil {
		return err
	}
	return bus.Emit(ctx, event.Event{Type: event.EventAgentComplete, Data: event.AgentCompleteData{FinalAnswer: answer}})
}
func TestFullOutputFallbackReusesMessagesAndIsolatesLateEvents(t *testing.T) {
	service, _, _, _ := newFullOutputHarness("")
	messages := &fallbackMessages{}
	service.messageService = messages
	late := make(chan struct{})
	lateDone := make(chan struct{})
	var requests []*types.QARequest
	service.sessionService = &fallbackSessionService{run: func(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
		requests = append(requests, req)
		if len(requests) == 1 {
			_ = bus.Emit(ctx, event.Event{Type: event.EventAgentFinalAnswer, Data: event.AgentFinalAnswerData{Content: "discard primary"}})
			<-ctx.Done()
			go func() { <-late; _ = fallbackAnswer(context.Background(), bus, "late primary"); close(lateDone) }()
			return nil // AgentQA reports cancellation through events and can return nil.
		}
		close(late)
		<-lateDone
		return fallbackAnswer(ctx, bus, "fallback answer")
	}}
	agent := &types.CustomAgent{Config: types.CustomAgentConfig{AgentMode: types.AgentModeSmartReasoning, ModelID: "primary", KnowledgeBases: []string{"kb-1"}}}
	ctx := context.WithValue(context.Background(), fullOutputFallbackKey{}, fullOutputFallbackConfig{modelID: "fallback", primaryTimeout: 20 * time.Millisecond, exitGrace: time.Second})
	answer, err := service.runQA(ctx, &types.Session{ID: "session-1"}, "question", agent, []string{"kb-1"}, nil, nil, "user-key", nil)
	if err != nil || answer != "fallback answer" {
		t.Fatalf("answer=%q err=%v", answer, err)
	}
	if !reflect.DeepEqual(messages.roles, []string{"user", "assistant"}) {
		t.Fatalf("created roles=%v", messages.roles)
	}
	if len(requests) != 2 {
		t.Fatalf("attempts=%d", len(requests))
	}
	a, b := requests[0], requests[1]
	if a.UserMessageID != b.UserMessageID || a.AssistantMessageID != b.AssistantMessageID || a.Session != b.Session {
		t.Fatal("fallback replaced message/session IDs")
	}
	if b.SummaryModelID != "fallback" || b.CustomAgent.Config.ModelID != "fallback" || agent.Config.ModelID != "primary" {
		t.Fatal("model override not scoped to fallback")
	}
	if !reflect.DeepEqual(a.KnowledgeBaseIDs, b.KnowledgeBaseIDs) || !reflect.DeepEqual(a.CustomAgent.Config.KnowledgeBases, b.CustomAgent.Config.KnowledgeBases) {
		t.Fatal("retrieval scope changed")
	}
}

func TestFullOutputFallbackFailureAndStop(t *testing.T) {
	for _, mode := range []string{"primary_error", "fallback_error", "stop", "uncooperative"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			release := make(chan struct{})
			defer close(release)
			var calls atomic.Int32
			service := &Service{sessionService: &fallbackSessionService{run: func(attempt context.Context, _ *types.QARequest, bus *event.EventBus) error {
				if calls.Add(1) == 2 {
					return errors.New("fallback unavailable")
				}
				if mode == "primary_error" {
					return errors.New("invalid request")
				}
				if mode == "stop" {
					cancel()
				}
				<-attempt.Done()
				if mode == "uncooperative" {
					<-release
				}
				return attempt.Err()
			}}}
			cfg := fullOutputFallbackConfig{modelID: "fallback", primaryTimeout: 10 * time.Millisecond, exitGrace: 10 * time.Millisecond}
			err := service.runFullOutputAgent(ctx, &types.QARequest{}, event.NewEventBus(), cfg)
			if err == nil {
				t.Fatal("expected error")
			}
			wantCalls := 1
			if mode == "fallback_error" {
				wantCalls = 2
			}
			if int(calls.Load()) != wantCalls {
				t.Fatalf("calls=%d want=%d", calls.Load(), wantCalls)
			}
			if mode == "stop" && !errors.Is(err, context.Canceled) {
				t.Fatalf("stop error=%v", err)
			}
			if mode == "uncooperative" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timeout error=%v", err)
			}
		})
	}
}

func TestFullOutputFallbackPrimarySuccess(t *testing.T) {
	calls := 0
	service := &Service{sessionService: &fallbackSessionService{run: func(ctx context.Context, _ *types.QARequest, bus *event.EventBus) error {
		calls++
		return fallbackAnswer(ctx, bus, "primary answer")
	}}}
	target := event.NewEventBus()
	var answer string
	target.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		answer += evt.Data.(event.AgentFinalAnswerData).Content
		return nil
	})
	err := service.runFullOutputAgent(context.Background(), &types.QARequest{}, target, fullOutputFallbackConfig{modelID: "fallback", primaryTimeout: time.Second, exitGrace: time.Second})
	if err != nil || calls != 1 || answer != "primary answer" {
		t.Fatalf("err=%v calls=%d answer=%q", err, calls, answer)
	}
}

func TestFullOutputFallbackHonorsParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	calls := 0
	service := &Service{sessionService: &fallbackSessionService{run: func(attempt context.Context, _ *types.QARequest, _ *event.EventBus) error {
		calls++
		<-attempt.Done()
		return attempt.Err()
	}}}
	err := service.runFullOutputAgent(ctx, &types.QARequest{}, event.NewEventBus(), fullOutputFallbackConfig{modelID: "fallback", primaryTimeout: 10 * time.Millisecond, exitGrace: time.Second})
	if !errors.Is(err, context.DeadlineExceeded) || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestFullOutputFallbackEnvironment(t *testing.T) {
	t.Setenv("IM_FALLBACK_MODEL_ID", "")
	if withFullOutputFallback(context.Background()).Value(fullOutputFallbackKey{}) != nil {
		t.Fatal("fallback enabled without configuration")
	}
	t.Setenv("IM_FALLBACK_MODEL_ID", "fallback")
	cfg, ok := withFullOutputFallback(context.Background()).Value(fullOutputFallbackKey{}).(fullOutputFallbackConfig)
	if !ok || cfg.modelID != "fallback" || cfg.primaryTimeout != 90*time.Second || cfg.exitGrace != 5*time.Second {
		t.Fatalf("fallback config=%#v", cfg)
	}
}

func TestFullOutputFallbackFailureCompletesHistory(t *testing.T) {
	service, _, _, _ := newFullOutputHarness("")
	calls := 0
	service.sessionService = &fallbackSessionService{run: func(ctx context.Context, _ *types.QARequest, _ *event.EventBus) error {
		calls++
		if calls == 1 {
			<-ctx.Done()
			return ctx.Err()
		}
		return errors.New("fallback unavailable")
	}}
	ctx := context.WithValue(context.Background(), fullOutputFallbackKey{}, fullOutputFallbackConfig{modelID: "fallback", primaryTimeout: 10 * time.Millisecond, exitGrace: time.Second})
	agent := &types.CustomAgent{Config: types.CustomAgentConfig{AgentMode: types.AgentModeSmartReasoning, ModelID: "primary"}}
	_, err := service.runQA(ctx, &types.Session{ID: "session-1"}, "question", agent, nil, nil, nil, "user-key", nil)
	if err == nil {
		t.Fatal("expected fallback failure")
	}
	messages := service.messageService.(*fullOutputMessageService)
	messages.mu.Lock()
	defer messages.mu.Unlock()
	if messages.updated == nil || !messages.updated.IsCompleted || messages.updated.Content != imErrorFallback {
		t.Fatalf("history=%#v", messages.updated)
	}
}
