package cache

import "math"

type CostCalculator struct {
	InputCostPer1M  float64
	OutputCostPer1M float64
	FallbackCostUSD float64
}

func NewCostCalculator(inputCostPer1M, outputCostPer1M, fallbackCostUSD float64) CostCalculator {
	return CostCalculator{
		InputCostPer1M:  inputCostPer1M,
		OutputCostPer1M: outputCostPer1M,
		FallbackCostUSD: fallbackCostUSD,
	}
}

func (c CostCalculator) CalculateMicros(promptTokens, completionTokens int64) int64 {
	if promptTokens <= 0 && completionTokens <= 0 {
		return c.FallbackMicros()
	}
	micros := float64(promptTokens)*c.InputCostPer1M + float64(completionTokens)*c.OutputCostPer1M
	if micros <= 0 {
		return 0
	}
	return int64(math.Round(micros))
}

func (c CostCalculator) FallbackMicros() int64 {
	if c.FallbackCostUSD <= 0 {
		return 0
	}
	return int64(math.Round(c.FallbackCostUSD * 1_000_000))
}

func MicrosToUSD(micros int64) float64 {
	return math.Round(float64(micros)) / 1_000_000
}
