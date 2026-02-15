package app

import (
	"fmt"
	"math"
)

const (
	TranscribeModel      = "gpt-4o-mini-transcribe"
	PricePerMinuteInUSD = 0.003
)

type CostEstimate struct {
	Minutes int
	USD     float64
	KRW     int
}

func EstimateCost(durationSec int, exchangeRate float64) CostEstimate {
	if durationSec < 0 {
		durationSec = 0
	}
	minutes := int(math.Ceil(float64(durationSec) / 60.0))
	usd := float64(minutes) * PricePerMinuteInUSD
	krw := int(math.Round(usd * exchangeRate))
	return CostEstimate{
		Minutes: minutes,
		USD:     usd,
		KRW:     krw,
	}
}

func FormatHHMMSS(totalSec int) string {
	if totalSec < 0 {
		totalSec = 0
	}
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
