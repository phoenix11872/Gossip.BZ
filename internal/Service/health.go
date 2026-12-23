package ingest_service

import (
	"context"

	"Gossipz.BZ/internal/resilience"
)

type ComponentHealth struct {
	Status    string               `json:"status"`
	Essential bool                 `json:"essential"`
	Message   string               `json:"message,omitempty"`
	Breaker   *resilience.Snapshot `json:"breaker,omitempty"`
}

type HealthReport struct {
	Status     string                     `json:"status"`
	Components map[string]ComponentHealth `json:"components"`
}

func (s *Service) Health(ctx context.Context) HealthReport {
	components := make(map[string]ComponentHealth, 6)
	essentialDown := false
	degraded := false

	vsCtx, cancelVS := withSubTimeout(ctx, s.nonCriticalTimeout)
	vsErr := s.store.Ping(vsCtx)
	cancelVS()
	if vsErr != nil {
		essentialDown = true
		components["vectorStore"] = ComponentHealth{
			Status:    "unhealthy",
			Essential: true,
			Message:   vsErr.Error(),
		}
	} else {
		components["vectorStore"] = ComponentHealth{
			Status:    "ok",
			Essential: true,
		}
	}

	components["llm"] = ComponentHealth{
		Status:    "ok",
		Essential: true,
	}

	if s.cache == nil {
		degraded = true
		components["semanticCache"] = ComponentHealth{
			Status:    "disabled",
			Essential: false,
			Message:   "semantic cache unavailable; requests bypass cache",
		}
	} else {
		snap := s.cacheBreaker.Snapshot()
		cCtx, cancelC := withSubTimeout(ctx, s.nonCriticalTimeout)
		cErr := s.cache.Ping(cCtx)
		cancelC()
		if cErr != nil || snap.State == resilience.StateOpen {
			degraded = true
			msg := ""
			if cErr != nil {
				msg = cErr.Error()
			}
			components["semanticCache"] = ComponentHealth{
				Status:    "degraded",
				Essential: false,
				Message:   msg,
				Breaker:   &snap,
			}
		} else {
			components["semanticCache"] = ComponentHealth{
				Status:    "ok",
				Essential: false,
				Breaker:   &snap,
			}
		}
	}

	if s.sessions == nil {
		degraded = true
		components["sessions"] = ComponentHealth{
			Status:    "disabled",
			Essential: false,
			Message:   "session store disabled; running statelessly",
		}
	} else {
		snap := s.sessionBreaker.Snapshot()
		status := "ok"
		if snap.State == resilience.StateOpen {
			status = "degraded"
			degraded = true
		}
		components["sessions"] = ComponentHealth{
			Status:    status,
			Essential: false,
			Breaker:   &snap,
		}
	}

	if s.metrics == nil {
		components["metrics"] = ComponentHealth{
			Status:    "disabled",
			Essential: false,
		}
	} else {
		snap := s.metricsBreaker.Snapshot()
		status := "ok"
		if snap.State == resilience.StateOpen {
			status = "degraded"
			degraded = true
		}
		components["metrics"] = ComponentHealth{
			Status:    status,
			Essential: false,
			Breaker:   &snap,
		}
	}

	if s.memories == nil {
		components["longTermMemory"] = ComponentHealth{
			Status:    "disabled",
			Essential: false,
		}
	} else {
		snap := s.memoryBreaker.Snapshot()
		mCtx, cancelM := withSubTimeout(ctx, s.memoryRecallTimeout)
		mErr := s.memories.Health(mCtx)
		cancelM()
		if mErr != nil || snap.State == resilience.StateOpen {
			degraded = true
			msg := ""
			if mErr != nil {
				msg = mErr.Error()
			}
			components["longTermMemory"] = ComponentHealth{
				Status:    "degraded",
				Essential: false,
				Message:   msg,
				Breaker:   &snap,
			}
		} else {
			components["longTermMemory"] = ComponentHealth{
				Status:    "ok",
				Essential: false,
				Breaker:   &snap,
			}
		}
	}

	overall := "ok"
	if essentialDown {
		overall = "unhealthy"
	} else if degraded {
		overall = "degraded"
	}
	return HealthReport{
		Status:     overall,
		Components: components,
	}
}
