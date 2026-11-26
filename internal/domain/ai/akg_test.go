package ai

import (
	"testing"
	"time"
)

func TestLookupAKGPMK2019(t *testing.T) {
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	male := "male"
	female := "female"

	tests := []struct {
		name       string
		gender     *string
		birthDate  *time.Time
		wantEnergy int
		wantGroup  string
	}{
		{
			name:       "fallback when nil",
			gender:     nil,
			birthDate:  nil,
			wantEnergy: 2150,
			wantGroup:  "rata-rata dewasa Indonesia",
		},
		{
			name:       "child 8 years",
			gender:     &male,
			birthDate:  ptrTime(time.Date(2018, 5, 10, 0, 0, 0, 0, time.UTC)),
			wantEnergy: 1650,
			wantGroup:  "anak 7-9 tahun",
		},
		{
			name:       "male 25 years",
			gender:     &male,
			birthDate:  ptrTime(time.Date(2001, 1, 15, 0, 0, 0, 0, time.UTC)),
			wantEnergy: 2650,
			wantGroup:  "laki-laki 19-29 tahun",
		},
		{
			name:       "female 25 years",
			gender:     &female,
			birthDate:  ptrTime(time.Date(2001, 1, 15, 0, 0, 0, 0, time.UTC)),
			wantEnergy: 2250,
			wantGroup:  "perempuan 19-29 tahun",
		},
		{
			name:       "female 70 years",
			gender:     &female,
			birthDate:  ptrTime(time.Date(1956, 3, 20, 0, 0, 0, 0, time.UTC)),
			wantEnergy: 1550,
			wantGroup:  "perempuan 65-80 tahun",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := LookupAKGPMK2019(tc.gender, tc.birthDate, now)
			if got.EnergyKcal != tc.wantEnergy {
				t.Errorf("EnergyKcal = %d, want %d", got.EnergyKcal, tc.wantEnergy)
			}
			if got.GroupLabel != tc.wantGroup {
				t.Errorf("GroupLabel = %q, want %q", got.GroupLabel, tc.wantGroup)
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time {
	return &t
}
