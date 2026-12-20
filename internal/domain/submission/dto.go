package submission

import "encoding/json"

// SubmitSurveyRequest - DTO untuk input hasil survey
type SubmitSurveyRequest struct {
	LocalID         string            `json:"local_id,omitempty"`
	SurveyID        string            `json:"survey_id" binding:"required"`
	ParticipantID   string            `json:"participant_id"`
	RespondentName  string            `json:"respondent_name"`
	RespondentEmail string            `json:"respondent_email"`
	MealsData       []MealData        `json:"meals_data"`
	DailyTotal      DailyTotal        `json:"daily_total"`
	MissingFoods    []MissingFoodData `json:"missing_foods"`
}

// MealData - detail makanan per waktu makan
type MealData struct {
	Name      string     `json:"name" binding:"required"`
	Time      string     `json:"time"`
	Foods     []FoodData `json:"foods"`
	MealTotal DailyTotal `json:"meal_total"`
}

// FoodData - detail makanan yang dikonsumsi
type FoodData struct {
	FoodID          string           `json:"food_id" binding:"required"`
	FoodName        string           `json:"food_name" binding:"required"`
	PortionGram     float64          `json:"portion_gram" binding:"required"`
	Portion         PortionDetails   `json:"portion"`
	Nutrients       NutrientValues   `json:"nutrients"`
	Additionals     []AdditionalItem `json:"additionals,omitempty"`      // Bahan tambahan / topping (Step 4)
	AdditionalFoods []FoodData       `json:"additional_foods,omitempty"` // Untuk toping / tambahan dari free search
}

// PortionDetails - detail cara ukur porsi
type PortionDetails struct {
	Method        string  `json:"method"`
	ImageID       string  `json:"image_id"`
	ImageLabel    string  `json:"image_label"`
	BaseWeight    float64 `json:"base_weight"`
	Quantity      float64 `json:"quantity"`
	Fraction      float64 `json:"fraction"`
	TotalQuantity float64 `json:"total_quantity"`
	CustomWeight  float64 `json:"custom_weight,omitempty"` // Jika user input berat custom
}

// NutrientValues - nilai gizi makanan
type NutrientValues struct {
	Energy  float64 `json:"energy"`
	Protein float64 `json:"protein"`
	Carbs   float64 `json:"carbs"`
	Fat     float64 `json:"fat"`
}

// DailyTotal - total gizi harian
type DailyTotal struct {
	Energy  float64 `json:"energy"`
	Protein float64 `json:"protein"`
	Carbs   float64 `json:"carbs"`
	Fat     float64 `json:"fat"`
}

// AdditionalItem - bahan tambahan/topping per makanan (Step 4: Additional Details)
// Contoh: {"food_id": "uuid-sambal", "name": "Sambal Terasi", "amount": "15g", "amount_value": 15, "unit": "g"}
type AdditionalItem struct {
	FoodID      string  `json:"food_id,omitempty"`    // ID makanan dari master DB jika dipilih via search
	Name        string  `json:"name" binding:"required"`
	Amount      string  `json:"amount"`       // Display string, e.g. "3g", "10ml"
	AmountValue float64 `json:"amount_value"` // Nilai numerik untuk kalkulasi
	Unit        string  `json:"unit"`         // Satuan: g, ml, mg, buah, sdm
	// Label foto porsi atlas bila takaran dipilih dari foto (Step 4); disimpan agar
	// saat laporan diedit ulang, responden melihat dasar takarannya.
	PortionLabel string `json:"portion_label,omitempty"`
}

// MissingFoodData - data makanan/minuman yang tidak ada di DB (dicatat manual).
// Responden boleh memberi estimasi berat & kategori supaya peneliti punya
// gambaran porsinya, walau item ini tidak punya nilai gizi.
type MissingFoodData struct {
	Name          string  `json:"name" binding:"required"`
	Description   string  `json:"description"`
	FoodType      string  `json:"food_type,omitempty"`      // "food" | "drink"
	EstimatedGram float64 `json:"estimated_gram,omitempty"` // estimasi berat (g) / volume (ml)
	CategoryID    string  `json:"category_id,omitempty"`
	CategoryName  string  `json:"category_name,omitempty"`
	// Estimasi porsi di Step 3: responden boleh meminjam foto porsi dari makanan
	// yang setara di database (mis. "nasi liwet" memakai foto "nasi putih").
	EquivalentFoodID   string `json:"equivalent_food_id,omitempty"`
	EquivalentFoodName string `json:"equivalent_food_name,omitempty"`
	PortionLabel       string `json:"portion_label,omitempty"`
}

// SubmissionResponse - response setelah submit
type SubmissionResponse struct {
	SubmissionID string `json:"submission_id"`
	Message      string `json:"message"`
	// Total gizi hasil hitung server (termasuk bahan tambahan). Halaman hasil
	// memakai angka ini agar sama dengan yang tersimpan di riwayat.
	DailyTotal *DailyTotal `json:"daily_total,omitempty"`
}

// ListSubmissionResponse - DTO untuk list submission di admin
type ListSubmissionResponse struct {
	ID              string          `json:"id"`
	RespondentName  string          `json:"respondent_name"`
	RespondentEmail string          `json:"respondent_email"`
	SubmittedAt     string          `json:"submitted_at"`
	MealCount       int             `json:"meal_count"`
	TotalFoods      int             `json:"total_foods"`
	TotalEnergy     float64         `json:"total_energy"`
	TotalProtein    float64         `json:"total_protein"`
	TotalCarbs      float64         `json:"total_carbs"`
	TotalFat        float64         `json:"total_fat"`
	MealsData       json.RawMessage `json:"meals_data,omitempty"`
	EditedAt        *string         `json:"edited_at,omitempty"`
}

// SubmissionDetailResponse - detail submission untuk admin
type SubmissionDetailResponse struct {
	ID              string          `json:"id"`
	SurveyID        string          `json:"survey_id"`
	RespondentName  string          `json:"respondent_name"`
	RespondentEmail string          `json:"respondent_email"`
	MealsData       json.RawMessage `json:"meals_data"`
	MissingFoods    json.RawMessage `json:"missing_foods"`
	DailyTotal      DailyTotal      `json:"daily_total"`
	SubmittedAt     string          `json:"submitted_at"`
	EditedAt        *string         `json:"edited_at,omitempty"`
}

// SaveDraftRequest - simpan draft recall (state wizard frontend, disimpan apa adanya)
type SaveDraftRequest struct {
	Data json.RawMessage `json:"data" binding:"required"`
}

// DraftResponse - draft recall milik user untuk satu survey
type DraftResponse struct {
	SurveyID  string          `json:"survey_id"`
	Data      json.RawMessage `json:"data,omitempty"`
	UpdatedAt string          `json:"updated_at"`
}

// BatchSyncRequest - DTO untuk batch submission dari offline queue
type BatchSyncRequest struct {
	Items []SubmitSurveyRequest `json:"items" binding:"required"`
}

// BatchSyncItemResult - hasil sync per item
type BatchSyncItemResult struct {
	LocalID  string `json:"local_id"`
	Status   string `json:"status"` // SYNCED, SKIPPED, FAILED
	ServerID string `json:"server_id,omitempty"`
	Message  string `json:"message,omitempty"`
}

// BatchSyncResponse - response dari batch sync endpoint
type BatchSyncResponse struct {
	Results     []BatchSyncItemResult `json:"results"`
	SyncedCount int                   `json:"synced_count"`
	FailedCount int                   `json:"failed_count"`
}
