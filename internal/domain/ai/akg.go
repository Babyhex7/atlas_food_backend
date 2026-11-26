package ai

import "time"

// AKGReference menyimpan nilai acuan Angka Kecukupan Gizi harian (PMK No. 28 Tahun 2019).
type AKGReference struct {
	GroupLabel string
	EnergyKcal int
	ProteinG   int
	CarbsG     int
	FatG       int
	Source     string
}

// DefaultAKGReference mengembalikan acuan rata-rata dewasa Indonesia sebagai fallback.
func DefaultAKGReference() AKGReference {
	return AKGReference{
		GroupLabel: "rata-rata dewasa Indonesia",
		EnergyKcal: 2150,
		ProteinG:   60,
		CarbsG:     320,
		FatG:       65,
		Source:     "Rata-rata dewasa Indonesia (fallback)",
	}
}

// LookupAKGPMK2019 menghitung kelompok umur dari tanggal lahir dan mengembalikan
// acuan AKG harian resmi sesuai Permenkes RI Nomor 28 Tahun 2019.
// Jika gender atau birthDate kosong, mengembalikan DefaultAKGReference().
func LookupAKGPMK2019(gender *string, birthDate *time.Time, now time.Time) AKGReference {
	if gender == nil || birthDate == nil || (*gender != "male" && *gender != "female") {
		return DefaultAKGReference()
	}

	years := ageYears(*birthDate, now)
	if years < 0 {
		return DefaultAKGReference()
	}

	if years < 1 {
		months := ageMonths(*birthDate, now)
		if months <= 5 {
			return AKGReference{"bayi 0-5 bulan", 550, 9, 59, 31, "PMK No. 28 Tahun 2019"}
		}
		return AKGReference{"bayi 6-11 bulan", 800, 15, 105, 35, "PMK No. 28 Tahun 2019"}
	}

	switch {
	case years <= 3:
		return AKGReference{"anak 1-3 tahun", 1350, 20, 215, 45, "PMK No. 28 Tahun 2019"}
	case years <= 6:
		return AKGReference{"anak 4-6 tahun", 1400, 25, 220, 50, "PMK No. 28 Tahun 2019"}
	case years <= 9:
		return AKGReference{"anak 7-9 tahun", 1650, 40, 250, 55, "PMK No. 28 Tahun 2019"}
	}

	if *gender == "male" {
		switch {
		case years <= 12:
			return AKGReference{"laki-laki 10-12 tahun", 2000, 50, 300, 65, "PMK No. 28 Tahun 2019"}
		case years <= 15:
			return AKGReference{"laki-laki 13-15 tahun", 2400, 70, 350, 80, "PMK No. 28 Tahun 2019"}
		case years <= 18:
			return AKGReference{"laki-laki 16-18 tahun", 2650, 75, 400, 85, "PMK No. 28 Tahun 2019"}
		case years <= 29:
			return AKGReference{"laki-laki 19-29 tahun", 2650, 65, 430, 75, "PMK No. 28 Tahun 2019"}
		case years <= 49:
			return AKGReference{"laki-laki 30-49 tahun", 2550, 65, 415, 70, "PMK No. 28 Tahun 2019"}
		case years <= 64:
			return AKGReference{"laki-laki 50-64 tahun", 2150, 65, 340, 60, "PMK No. 28 Tahun 2019"}
		case years <= 80:
			return AKGReference{"laki-laki 65-80 tahun", 1800, 64, 275, 50, "PMK No. 28 Tahun 2019"}
		default:
			return AKGReference{"laki-laki 80+ tahun", 1600, 64, 235, 45, "PMK No. 28 Tahun 2019"}
		}
	}

	// female
	switch {
	case years <= 12:
		return AKGReference{"perempuan 10-12 tahun", 1900, 55, 280, 65, "PMK No. 28 Tahun 2019"}
	case years <= 15:
		return AKGReference{"perempuan 13-15 tahun", 2050, 65, 300, 70, "PMK No. 28 Tahun 2019"}
	case years <= 18:
		return AKGReference{"perempuan 16-18 tahun", 2100, 65, 300, 70, "PMK No. 28 Tahun 2019"}
	case years <= 29:
		return AKGReference{"perempuan 19-29 tahun", 2250, 60, 360, 65, "PMK No. 28 Tahun 2019"}
	case years <= 49:
		return AKGReference{"perempuan 30-49 tahun", 2150, 60, 340, 60, "PMK No. 28 Tahun 2019"}
	case years <= 64:
		return AKGReference{"perempuan 50-64 tahun", 1800, 60, 280, 50, "PMK No. 28 Tahun 2019"}
	case years <= 80:
		return AKGReference{"perempuan 65-80 tahun", 1550, 58, 215, 45, "PMK No. 28 Tahun 2019"}
	default:
		return AKGReference{"perempuan 80+ tahun", 1400, 58, 195, 40, "PMK No. 28 Tahun 2019"}
	}
}

func ageYears(birthDate, now time.Time) int {
	years := now.Year() - birthDate.Year()
	if now.Month() < birthDate.Month() || (now.Month() == birthDate.Month() && now.Day() < birthDate.Day()) {
		years--
	}
	return years
}

func ageMonths(birthDate, now time.Time) int {
	months := (now.Year()-birthDate.Year())*12 + int(now.Month()-birthDate.Month())
	if now.Day() < birthDate.Day() {
		months--
	}
	if months < 0 {
		return 0
	}
	return months
}
