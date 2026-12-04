package context

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const MaxWakeAnalysisSourceBytes = 6 << 10

const (
	WakeAnalysisRunning         = "running"
	WakeAnalysisCompletedReview = "completed_review_only"
	WakeAnalysisFailed          = "failed"
	WakeAnalysisCancelled       = "cancelled"
)

var (
	ErrWakeAnalysisSourceTooLarge = errors.New("event exceeds the local analysis size limit")
	ErrWakeAnalysisConflict       = errors.New("wake cannot be analyzed in its current state")
	ErrWakeAnalysisSourceChanged  = errors.New("event source no longer matches its consented digest")
	ErrWakeAnalysisReferenceOnly  = errors.New("source-reference wake has no event body for local analysis")
)

type WakeAnalysisItem struct {
	Category  string `json:"category"`
	Quote     string `json:"quote"`
	StartByte int    `json:"start_byte"`
	EndByte   int    `json:"end_byte"`
	Status    string `json:"status"`
}

type WakeAnalysis struct {
	Status       string             `json:"status"`
	Purpose      string             `json:"purpose"`
	SourceSHA256 string             `json:"source_sha256"`
	ModelName    string             `json:"model_name"`
	ModelDigest  string             `json:"model_digest"`
	StartedAt    time.Time          `json:"started_at"`
	FinishedAt   *time.Time         `json:"finished_at,omitempty"`
	Items        []WakeAnalysisItem `json:"items"`
	Rejected     int                `json:"rejected"`
	ErrorCode    string             `json:"error_code,omitempty"`
}

// WakeAnalysisPacket is the exact event material disclosed by the owner before
// granting one model and one purpose. Source contains no other session context.
type WakeAnalysisPacket struct {
	Wake         WakeRequest
	Event        Event
	Source       []byte
	SourceSHA256 string
}

// WakeAnalysisPacket returns a bounded, deterministic packet for one queued
// wake. The event body is not copied into any other agent or session context.
func (c *WakeCoordinator) WakeAnalysisPacket(wakeID string) (WakeAnalysisPacket, error) {
	wakeID = strings.TrimSpace(wakeID)
	if wakeID == "" || len(wakeID) > 128 {
		return WakeAnalysisPacket{}, ErrWakeNotFound
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.wakeAnalysisPacketLocked(wakeID)
}

func (c *WakeCoordinator) wakeAnalysisPacketLocked(wakeID string) (WakeAnalysisPacket, error) {
	var wake *WakeRequest
	for index := range c.wakes {
		if c.wakes[index].ID == wakeID {
			wake = &c.wakes[index]
			break
		}
	}
	if wake == nil {
		return WakeAnalysisPacket{}, ErrWakeNotFound
	}
	if wake.State != WakeStateQueued || wake.SessionState != WakeSessionInitialized {
		return WakeAnalysisPacket{}, ErrWakeAnalysisConflict
	}
	if wake.Analysis != nil && wake.Analysis.Status == WakeAnalysisRunning {
		return WakeAnalysisPacket{}, ErrWakeAnalysisConflict
	}
	var event *Event
	for index := range c.events {
		if c.events[index].ID == wake.EventID {
			event = &c.events[index]
			break
		}
	}
	if event == nil {
		return WakeAnalysisPacket{}, ErrInvalidEvent
	}
	if event.ReferenceOnly {
		return WakeAnalysisPacket{}, ErrWakeAnalysisReferenceOnly
	}
	source := []byte("Event kind: " + event.Kind + "\nSubject: " + event.Subject + "\n\n" + event.Body)
	if len(source) == 0 || len(source) > MaxWakeAnalysisSourceBytes {
		return WakeAnalysisPacket{}, ErrWakeAnalysisSourceTooLarge
	}
	digest := sha256.Sum256(source)
	return WakeAnalysisPacket{Wake: cloneWakeRequest(*wake), Event: *event, Source: source, SourceSHA256: hex.EncodeToString(digest[:])}, nil
}

// BeginWakeAnalysis atomically claims a queued wake for one source/model pair.
// A failed or cancelled run may be retried; completed output remains review-only.
func (c *WakeCoordinator) BeginWakeAnalysis(wakeID, sourceSHA256, modelName, modelDigest, purpose string) (WakeAnalysisPacket, error) {
	wakeID = strings.TrimSpace(wakeID)
	if wakeID == "" || len(wakeID) > 128 || strings.TrimSpace(modelName) == "" || strings.TrimSpace(modelDigest) == "" || strings.TrimSpace(purpose) == "" {
		return WakeAnalysisPacket{}, ErrWakeAnalysisConflict
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	packet, err := c.wakeAnalysisPacketLocked(wakeID)
	if err != nil {
		return WakeAnalysisPacket{}, err
	}
	index := c.wakeIndexLocked(wakeID)
	if index < 0 {
		return WakeAnalysisPacket{}, ErrWakeNotFound
	}
	wake := c.wakes[index]
	if !strings.EqualFold(packet.SourceSHA256, sourceSHA256) {
		return WakeAnalysisPacket{}, ErrWakeAnalysisSourceChanged
	}
	if wake.Analysis != nil {
		switch wake.Analysis.Status {
		case WakeAnalysisRunning:
			return WakeAnalysisPacket{}, ErrWakeAnalysisConflict
		case WakeAnalysisCompletedReview:
			return WakeAnalysisPacket{}, ErrWakeAnalysisConflict
		}
	}
	wake.Analysis = &WakeAnalysis{
		Status:       WakeAnalysisRunning,
		Purpose:      purpose,
		SourceSHA256: packet.SourceSHA256,
		ModelName:    modelName,
		ModelDigest:  strings.ToLower(modelDigest),
		StartedAt:    time.Now().UTC(),
		Items:        make([]WakeAnalysisItem, 0),
	}
	c.wakes[index] = wake
	packet.Wake = cloneWakeRequest(wake)
	return packet, nil
}

func (c *WakeCoordinator) CompleteWakeAnalysis(wakeID, sourceSHA256 string, items []WakeAnalysisItem, rejected int) (WakeRequest, error) {
	if rejected < 0 || len(items) > 5 {
		return WakeRequest{}, ErrWakeAnalysisConflict
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	index := c.wakeIndexLocked(wakeID)
	if index < 0 {
		return WakeRequest{}, ErrWakeNotFound
	}
	wake := c.wakes[index]
	if wake.Analysis == nil || wake.Analysis.Status != WakeAnalysisRunning {
		return WakeRequest{}, ErrWakeAnalysisConflict
	}
	if !strings.EqualFold(wake.Analysis.SourceSHA256, sourceSHA256) {
		return WakeRequest{}, ErrWakeAnalysisSourceChanged
	}
	finished := time.Now().UTC()
	wake.Analysis.Status = WakeAnalysisCompletedReview
	wake.Analysis.FinishedAt = &finished
	wake.Analysis.Items = append([]WakeAnalysisItem(nil), items...)
	wake.Analysis.Rejected = rejected
	wake.State = WakeStateReviewRequired
	wake.SessionState = WakeSessionReviewRequired
	c.wakes[index] = wake
	c.markCurrentAgentForReview(wake)
	return cloneWakeRequest(wake), nil
}

func (c *WakeCoordinator) FailWakeAnalysis(wakeID, sourceSHA256, status, errorCode string) (WakeRequest, error) {
	if status != WakeAnalysisFailed && status != WakeAnalysisCancelled {
		return WakeRequest{}, fmt.Errorf("%w: unsupported terminal status", ErrWakeAnalysisConflict)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	index := c.wakeIndexLocked(wakeID)
	if index < 0 {
		return WakeRequest{}, ErrWakeNotFound
	}
	wake := c.wakes[index]
	if wake.Analysis == nil || wake.Analysis.Status != WakeAnalysisRunning {
		return WakeRequest{}, ErrWakeAnalysisConflict
	}
	if !strings.EqualFold(wake.Analysis.SourceSHA256, sourceSHA256) {
		return WakeRequest{}, ErrWakeAnalysisSourceChanged
	}
	finished := time.Now().UTC()
	wake.Analysis.Status = status
	wake.Analysis.FinishedAt = &finished
	wake.Analysis.Items = make([]WakeAnalysisItem, 0)
	wake.Analysis.Rejected = 0
	wake.Analysis.ErrorCode = errorCode
	c.wakes[index] = wake
	return cloneWakeRequest(wake), nil
}

func (c *WakeCoordinator) wakeIndexLocked(wakeID string) int {
	for index := range c.wakes {
		if c.wakes[index].ID == wakeID {
			return index
		}
	}
	return -1
}

func (c *WakeCoordinator) markCurrentAgentForReview(wake WakeRequest) {
	agent, ok := c.agents[wake.AgentID]
	if !ok || agent.CurrentWakeRequest != wake.ID {
		return
	}
	agent.State = WakeReviewRequired
	c.agents[agent.ID] = agent
}
