package submission

import (
	fooddomain "atlas_food/internal/domain/food"
	"strings"
	"testing"
	"time"
)

type stubFoodRepo struct {
	fooddomain.Repository
	nutrients map[string][]fooddomain.FoodNutrient
}

func (s *stubFoodRepo) GetFoodByID(id string) (*fooddomain.Food, error) {
	return &fooddomain.Food{ID: id, Name: id}, nil
}

func (s *stubFoodRepo) GetNutrientsByFoodID(foodID string) ([]fooddomain.FoodNutrient, error) {
	return s.nutrients[foodID], nil
}

func TestAdditionalToGram(t *testing.T) {
	cases := []struct {
		val  float64
		unit string
		want float64
	}{
		{10, "g", 10},
		{2, "sdt", 10},
		{1, "sdm", 15},
		{1, "gelas", 240},
		{1, "porsi", 15},
	}
	for _, tc := range cases {
		if got := additionalToGram(tc.val, tc.unit); got != tc.want {
			t.Errorf("additionalToGram(%v, %q) = %v, want %v", tc.val, tc.unit, got, tc.want)
		}
	}
}

func TestCalculateTotalsIncludesAdditionals(t *testing.T) {
	repo := &stubFoodRepo{
		nutrients: map[string][]fooddomain.FoodNutrient{
			"nasi-1": {
				{ValuePer100g: 130, NutrientType: fooddomain.NutrientType{Code: "energy"}},
				{ValuePer100g: 2.7, NutrientType: fooddomain.NutrientType{Code: "protein"}},
				{ValuePer100g: 28, NutrientType: fooddomain.NutrientType{Code: "carbs"}},
				{ValuePer100g: 0.3, NutrientType: fooddomain.NutrientType{Code: "fat"}},
			},
			"minyak-1": {
				{ValuePer100g: 900, NutrientType: fooddomain.NutrientType{Code: "energy"}},
				{ValuePer100g: 0, NutrientType: fooddomain.NutrientType{Code: "protein"}},
				{ValuePer100g: 0, NutrientType: fooddomain.NutrientType{Code: "carbs"}},
				{ValuePer100g: 100, NutrientType: fooddomain.NutrientType{Code: "fat"}},
			},
		},
	}

	svc := &submissionService{foodRepo: repo}
	req := SubmitSurveyRequest{
		MealsData: []MealData{
			{
				Name: "Pagi",
				Foods: []FoodData{
					{
						FoodID:      "nasi-1",
						FoodName:    "Nasi Putih",
						PortionGram: 100,
						Additionals: []AdditionalItem{
							{FoodID: "minyak-1", Name: "Minyak Goreng", AmountValue: 1, Unit: "sdm"}, // 15g = 135 kcal, 15g fat
						},
					},
				},
			},
		},
	}

	if err := svc.calculateTotals(&req); err != nil {
		t.Fatalf("calculateTotals error: %v", err)
	}

	// 130 + 135 = 265 kcal; 0.3 + 15 = 15.3g fat
	if req.DailyTotal.Energy != 265 {
		t.Errorf("DailyTotal.Energy = %v, want 265", req.DailyTotal.Energy)
	}
	if req.DailyTotal.Fat != 15.3 {
		t.Errorf("DailyTotal.Fat = %v, want 15.3", req.DailyTotal.Fat)
	}
}

type stubSubmissionRepo struct {
	Repository
	items []SurveySubmission
}

func (s *stubSubmissionRepo) ListSubmissionsBySurvey(surveyID string, page, limit int) ([]SurveySubmission, int64, error) {
	if page > 1 {
		return nil, int64(len(s.items)), nil
	}
	return s.items, int64(len(s.items)), nil
}

func TestExportSubmissionsCSV(t *testing.T) {
	repo := &stubSubmissionRepo{
		items: []SurveySubmission{
			{
				ID:             "sub-001",
				RespondentName: "Budi Santoso",
				MealsData: `[
					{"name":"Pagi","time":"07:00","foods":[
						{"food_name":"Nasi Putih","portion_gram":150,"nutrients":{"energy":195,"protein":4.05,"carbs":42,"fat":0.45},"additionals":[{"name":"Telur Dadar","amount_value":1,"unit":"porsi"}]},
						{"food_name":"Ayam Goreng","portion_gram":80,"nutrients":{"energy":208,"protein":21.6,"carbs":0,"fat":12.8},"additionals":[{"name":"Sambal Terasi","amount":"15g"},{"name":"Minyak Goreng","amount_value":1,"unit":"sdm"}]}
					]}
				]`,
				MissingFoods: `[{"name":"Es Cendol Dawet"},{"name":"Kue Lumpur"}]`,
				SubmittedAt:  time.Date(2026, 11, 26, 7, 30, 0, 0, time.UTC),
			},
			{
				ID:             "sub-002",
				RespondentName: "Siti Aminah",
				MealsData:      `[]`,
				MissingFoods:   `[{"name":"Lontong Balap"}]`,
				SubmittedAt:    time.Date(2026, 11, 26, 8, 15, 0, 0, time.UTC),
			},
		},
	}

	svc := &submissionService{repo: repo}
	data, filename, err := svc.ExportSubmissionsCSV("survey-123")
	if err != nil {
		t.Fatalf("ExportSubmissionsCSV error: %v", err)
	}

	csvStr := string(data)
	t.Logf("Filename: %s\n%s", filename, csvStr)

	if !strings.Contains(csvStr, "Additionals,MissingFoods") {
		t.Errorf("header CSV belum memuat kolom Additionals & MissingFoods")
	}
	if !strings.Contains(csvStr, "Sambal Terasi (15g); Minyak Goreng (1 sdm)") {
		t.Errorf("kolom Additionals tidak sesuai: %s", csvStr)
	}
	if !strings.Contains(csvStr, "Lontong Balap") {
		t.Errorf("missing_foods untuk submission tanpa katalog tidak muncul: %s", csvStr)
	}
}
