package submission

import (
	fooddomain "atlas_food/internal/domain/food"
	"testing"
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

func TestValidateRecallContent(t *testing.T) {
	ok := SubmitSurveyRequest{MissingFoods: []MissingFoodData{{Name: "  Seblak  ", EstimatedGram: 200}}}
	if err := validateRecallContent(&ok); err != nil {
		t.Fatalf("item manual dengan estimasi valid ditolak: %v", err)
	}
	if ok.MissingFoods[0].Name != "Seblak" {
		t.Errorf("nama item manual tidak di-trim: %q", ok.MissingFoods[0].Name)
	}

	bad := SubmitSurveyRequest{MissingFoods: []MissingFoodData{{Name: "Seblak", EstimatedGram: -5}}}
	if err := validateRecallContent(&bad); err == nil {
		t.Error("estimasi berat negatif harus ditolak")
	}

	noPortion := SubmitSurveyRequest{MealsData: []MealData{{Name: "Sarapan", Foods: []FoodData{{FoodID: "x", FoodName: "x"}}}}}
	if err := validateRecallContent(&noPortion); err == nil {
		t.Error("makanan tanpa porsi harus ditolak")
	}
}

func TestDescribeMissingFood(t *testing.T) {
	cases := []struct {
		in   MissingFoodData
		want string
	}{
		{MissingFoodData{Name: "Seblak"}, "Seblak"},
		{MissingFoodData{Name: "Seblak", EstimatedGram: 250, CategoryName: "Aneka Mie"}, "Seblak (≈250 g, Aneka Mie)"},
		{MissingFoodData{Name: "Es Kopi Aren", FoodType: "drink", EstimatedGram: 300}, "Es Kopi Aren (≈300 ml)"},
		// Estimasi lewat foto makanan setara (Step 3) ikut tercatat di ekspor.
		{MissingFoodData{Name: "Nasi Liwet", EstimatedGram: 150, EquivalentFoodName: "Nasi", PortionLabel: "C"}, "Nasi Liwet (≈150 g, setara Nasi porsi C)"},
	}
	for _, c := range cases {
		if got := describeMissingFood(c.in); got != c.want {
			t.Errorf("describeMissingFood(%+v) = %q, mau %q", c.in, got, c.want)
		}
	}
}
