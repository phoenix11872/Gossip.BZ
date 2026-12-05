package cache

import "testing"

func TestCostCalculator_CalculateMicros(t *testing.T) {
	calc := NewCostCalculator(0.15, 0.60, 0.0005)

	tests := []struct {
		name             string
		promptTokens     int64
		completionTokens int64
		wantMicros       int64
	}{
		{
			name:             "token based cost",
			promptTokens:     2000,
			completionTokens: 500,
			wantMicros:       600,
		},
		{
			name:             "falls back when metadata missing",
			promptTokens:     0,
			completionTokens: 0,
			wantMicros:       500,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := calc.CalculateMicros(tc.promptTokens, tc.completionTokens)
			if got != tc.wantMicros {
				t.Fatalf("CalculateMicros(%d, %d) = %d, want %d", tc.promptTokens, tc.completionTokens, got, tc.wantMicros)
			}
		})
	}
}

func TestBuildMetricsSnapshot(t *testing.T) {
	t.Run("zero requests", func(t *testing.T) {
		snap := BuildMetricsSnapshot(RawCounters{}, 0.15)
		if snap.TotalRequests != 0 || snap.HitRate != 0 || snap.AvgCachedLatencyMs != 0 || snap.AvgUncachedLatencyMs != 0 {
			t.Fatalf("expected zeroed snapshot, got %+v", snap)
		}
		if snap.SimilarityThreshold != 0.15 {
			t.Fatalf("expected threshold 0.15, got %v", snap.SimilarityThreshold)
		}
	})

	t.Run("derived metrics calculation", func(t *testing.T) {
		raw := RawCounters{
			Hits:                  3,
			Misses:                1,
			HitLatencyUs:          150_000,
			MissLatencyUs:         900_000,
			SavedCostMicros:       1800,
			SavedPromptTokens:     6000,
			SavedCompletionTokens: 1500,
			TotalLLMCostMicros:    600,
		}
		snap := BuildMetricsSnapshot(raw, 0.15)
		if snap.TotalRequests != 4 {
			t.Fatalf("TotalRequests = %d, want 4", snap.TotalRequests)
		}
		if snap.HitRate != 0.75 {
			t.Fatalf("HitRate = %v, want 0.75", snap.HitRate)
		}
		if snap.AvgCachedLatencyMs != 50 {
			t.Fatalf("AvgCachedLatencyMs = %v, want 50", snap.AvgCachedLatencyMs)
		}
		if snap.AvgUncachedLatencyMs != 900 {
			t.Fatalf("AvgUncachedLatencyMs = %v, want 900", snap.AvgUncachedLatencyMs)
		}
		if snap.LatencySpeedupFactor != 18 {
			t.Fatalf("LatencySpeedupFactor = %v, want 18", snap.LatencySpeedupFactor)
		}
		if snap.EstimatedCostSavingsUSD != 0.0018 {
			t.Fatalf("EstimatedCostSavingsUSD = %v, want 0.0018", snap.EstimatedCostSavingsUSD)
		}
		if snap.TotalLLMCostUSD != 0.0006 {
			t.Fatalf("TotalLLMCostUSD = %v, want 0.0006", snap.TotalLLMCostUSD)
		}
	})
}
