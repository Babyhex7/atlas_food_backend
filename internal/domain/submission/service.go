package submission

import (
	fooddomain "atlas_food/internal/domain/food"
	"atlas_food/internal/domain/survey"
	"atlas_food/internal/pkg/utils"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service - interface untuk business logic submission
type Service interface {
	SubmitSurvey(req SubmitSurveyRequest, userID string) (*SubmissionResponse, error)
	BatchSubmitSurveys(req BatchSyncRequest, userID string) (*BatchSyncResponse, error)
	ListSubmissions(surveyID string, page, limit int) ([]ListSubmissionResponse, int64, error)
	GetMySubmissions(userID, userEmail string, page, limit int) ([]ListSubmissionResponse, int64, error)
	GetSubmissionDetail(id string) (*SubmissionDetailResponse, error)
	GetMySubmissionDetail(id, userID, userEmail string) (*SubmissionDetailResponse, error)
	ExportSubmissionsCSV(surveyID string) ([]byte, string, error)
	UpdateMySubmission(id string, req SubmitSurveyRequest, userID, userEmail string) (*SubmissionResponse, error)

	SaveDraft(userID, surveyID string, data json.RawMessage) (*DraftResponse, error)
	GetDraft(userID, surveyID string) (*DraftResponse, error)
	ListDrafts(userID string) ([]DraftResponse, error)
	DeleteDraft(userID, surveyID string) error
}

// maxDraftBytes - batas ukuran draft. State wizard tanpa snapshot foto jauh di
// bawah ini; batas mencegah klien menjadikan tabel draft tempat menaruh blob.
const maxDraftBytes = 512 * 1024

type submissionService struct {
	repo       Repository
	surveyRepo survey.Repository
	foodRepo   fooddomain.Repository
}

// NewService - buat instance service submission
func NewService(repo Repository, surveyRepo survey.Repository, foodRepo fooddomain.Repository) Service {
	return &submissionService{repo: repo, surveyRepo: surveyRepo, foodRepo: foodRepo}
}

// SubmitSurvey - simpan hasil recall dari respondent
// userID diambil dari JWT (bukan dari body request) agar participant tidak bisa dipalsukan (anti-IDOR).
func (s *submissionService) SubmitSurvey(req SubmitSurveyRequest, userID string) (*SubmissionResponse, error) {
	// IDEMPOTENCY CHECK
	if req.LocalID != "" {
		existing, err := s.repo.FindByLocalID(req.LocalID)
		if err == nil && existing != nil {
			return &SubmissionResponse{
				SubmissionID: existing.ID,
				Message:      "Survey sudah pernah diterima (idempotent)",
				DailyTotal: &DailyTotal{
					Energy:  existing.TotalEnergy,
					Protein: existing.TotalProtein,
					Carbs:   existing.TotalCarbs,
					Fat:     existing.TotalFat,
				},
			}, nil
		}
	}
	if req.SurveyID == "" {
		return nil, errors.New("survey_id wajib diisi")
	}
	if len(req.MealsData) == 0 && len(req.MissingFoods) == 0 {
		return nil, errors.New("minimal 1 waktu makan atau catatan makanan harus diisi")
	}
	if userID == "" {
		return nil, utils.NewAppError(401, "UNAUTHORIZED", "Login diperlukan")
	}

	// Verifikasi survey benar-benar ada dan masih aktif (mencegah submit ke survey
	// yang belum pernah di-access, sudah closed, atau di luar rentang tanggal).
	if err := s.ensureSurveyOpen(req.SurveyID); err != nil {
		return nil, err
	}

	// Participant selalu diresolusi dari (surveyID, userID) di server, bukan dari
	// participant_id yang dikirim client, supaya tidak bisa submit atas nama
	// participant lain.
	participant, err := s.surveyRepo.GetParticipantBySurveyAndUser(req.SurveyID, userID)
	if err != nil {
		return nil, utils.NewAppError(403, "NOT_JOINED", "Anda belum bergabung ke survey ini")
	}
	req.ParticipantID = participant.ID
	if req.RespondentName == "" {
		req.RespondentName = participant.Alias
	}

	if err := validateRecallContent(&req); err != nil {
		return nil, err
	}

	// Marshal data ke JSON string untuk disimpan di DB
	mealsJSON, err := json.Marshal(req.MealsData)
	if err != nil {
		return nil, errors.New("gagal memproses data makanan")
	}

	missingJSON, _ := json.Marshal(req.MissingFoods)

	// Buat model submission
	submission := &SurveySubmission{
		ID:              uuid.New().String(),
		SurveyID:        req.SurveyID,
		RespondentName:  req.RespondentName,
		RespondentEmail: req.RespondentEmail,
		MealsData:       string(mealsJSON),
		MissingFoods:    string(missingJSON),
		SubmittedAt:     time.Now(),
	}

	if req.LocalID != "" {
		locID := req.LocalID
		submission.LocalID = &locID
	}

	if req.ParticipantID != "" {
		pID := req.ParticipantID
		submission.ParticipantID = &pID
	}

	// Calculate/Verify totals
	if err := s.calculateTotals(&req); err != nil {
		return nil, err
	}

	// Update meals JSON with calculated totals
	updatedMealsJSON, _ := json.Marshal(req.MealsData)
	submission.MealsData = string(updatedMealsJSON)

	// Set aggregate totals
	submission.TotalEnergy = req.DailyTotal.Energy
	submission.TotalProtein = req.DailyTotal.Protein
	submission.TotalCarbs = req.DailyTotal.Carbs
	submission.TotalFat = req.DailyTotal.Fat

	// Simpan ke database
	if err := s.repo.CreateSubmission(submission); err != nil {
		return nil, errors.New("gagal menyimpan hasil survey")
	}

	// Recall sudah terkirim: draft-nya tidak lagi berguna dan hanya akan
	// menawarkan "lanjutkan" untuk data yang sudah dilaporkan.
	_ = s.repo.DeleteDraft(userID, req.SurveyID)

	return &SubmissionResponse{
		SubmissionID: submission.ID,
		Message:      "Survey berhasil dikirim, terima kasih!",
		DailyTotal:   &req.DailyTotal,
	}, nil
}

// BatchSubmitSurveys - memproses banyak submission offline sekaligus secara idempotent
func (s *submissionService) BatchSubmitSurveys(req BatchSyncRequest, userID string) (*BatchSyncResponse, error) {
	if len(req.Items) == 0 {
		return nil, errors.New("tidak ada item untuk disinkronkan")
	}

	results := make([]BatchSyncItemResult, 0, len(req.Items))
	syncedCount := 0
	failedCount := 0

	for _, item := range req.Items {
		localID := item.LocalID

		// Cek Idempotency terlebih dahulu untuk batch item
		if localID != "" {
			existing, err := s.repo.FindByLocalID(localID)
			if err == nil && existing != nil {
				results = append(results, BatchSyncItemResult{
					LocalID:  localID,
					Status:   "SKIPPED",
					ServerID: existing.ID,
					Message:  "Data sudah pernah tersimpan di server",
				})
				syncedCount++
				continue
			}
		}

		res, err := s.SubmitSurvey(item, userID)
		if err != nil {
			failedCount++
			errMsg := err.Error()
			if appErr, ok := err.(*utils.AppError); ok {
				errMsg = appErr.Message
			}
			results = append(results, BatchSyncItemResult{
				LocalID: localID,
				Status:  "FAILED",
				Message: errMsg,
			})
		} else {
			syncedCount++
			results = append(results, BatchSyncItemResult{
				LocalID:  localID,
				Status:   "SYNCED",
				ServerID: res.SubmissionID,
				Message:  res.Message,
			})
		}
	}

	return &BatchSyncResponse{
		Results:     results,
		SyncedCount: syncedCount,
		FailedCount: failedCount,
	}, nil
}

// ListSubmissions - list submission untuk admin
func (s *submissionService) ListSubmissions(surveyID string, page, limit int) ([]ListSubmissionResponse, int64, error) {
	submissions, total, err := s.repo.ListSubmissionsBySurvey(surveyID, page, limit)
	if err != nil {
		return nil, 0, err
	}

	resp := make([]ListSubmissionResponse, len(submissions))
	for i, sub := range submissions {
		var meals []MealData
		json.Unmarshal([]byte(sub.MealsData), &meals)

		foodCount := 0
		for _, m := range meals {
			foodCount += len(m.Foods)
		}

		resp[i] = ListSubmissionResponse{
			ID:              sub.ID,
			RespondentName:  sub.RespondentName,
			RespondentEmail: sub.RespondentEmail,
			SubmittedAt:     sub.SubmittedAt.Format("2006-01-02 15:04:05"),
			MealCount:       len(meals),
			TotalFoods:      foodCount,
			TotalEnergy:     sub.TotalEnergy,
			TotalProtein:    sub.TotalProtein,
			TotalCarbs:      sub.TotalCarbs,
			TotalFat:        sub.TotalFat,
			MealsData:       json.RawMessage(sub.MealsData),
			EditedAt:        formatOptionalTime(sub.EditedAt),
		}
	}

	return resp, total, nil
}

// GetMySubmissions - list submission milik user yang sedang login (respondent)
func (s *submissionService) GetMySubmissions(userID, userEmail string, page, limit int) ([]ListSubmissionResponse, int64, error) {
	submissions, total, err := s.repo.ListSubmissionsByUserID(userID, userEmail, page, limit)
	if err != nil {
		return nil, 0, err
	}

	resp := make([]ListSubmissionResponse, len(submissions))
	for i, sub := range submissions {
		var meals []MealData
		json.Unmarshal([]byte(sub.MealsData), &meals)

		foodCount := 0
		for _, m := range meals {
			foodCount += len(m.Foods)
		}

		resp[i] = ListSubmissionResponse{
			ID:              sub.ID,
			RespondentName:  sub.RespondentName,
			RespondentEmail: sub.RespondentEmail,
			SubmittedAt:     sub.SubmittedAt.Format("2006-01-02 15:04:05"),
			MealCount:       len(meals),
			TotalFoods:      foodCount,
			TotalEnergy:     sub.TotalEnergy,
			TotalProtein:    sub.TotalProtein,
			TotalCarbs:      sub.TotalCarbs,
			TotalFat:        sub.TotalFat,
			MealsData:       json.RawMessage(sub.MealsData),
			EditedAt:        formatOptionalTime(sub.EditedAt),
		}
	}

	return resp, total, nil
}

// GetSubmissionDetail - detail submission untuk admin
func (s *submissionService) GetSubmissionDetail(id string) (*SubmissionDetailResponse, error) {
	sub, err := s.repo.GetSubmissionByID(id)
	if err != nil {
		return nil, utils.NewAppError(404, "NOT_FOUND", "Submission tidak ditemukan")
	}

	return &SubmissionDetailResponse{
		ID:              sub.ID,
		SurveyID:        sub.SurveyID,
		RespondentName:  sub.RespondentName,
		RespondentEmail: sub.RespondentEmail,
		MealsData:       json.RawMessage(sub.MealsData),
		MissingFoods:    json.RawMessage(sub.MissingFoods),
		DailyTotal: DailyTotal{
			Energy:  sub.TotalEnergy,
			Protein: sub.TotalProtein,
			Carbs:   sub.TotalCarbs,
			Fat:     sub.TotalFat,
		},
		SubmittedAt: sub.SubmittedAt.Format("2006-01-02 15:04:05"),
		EditedAt:    formatOptionalTime(sub.EditedAt),
	}, nil
}

// GetMySubmissionDetail - detail submission milik user yang sedang login
func (s *submissionService) GetMySubmissionDetail(id, userID, userEmail string) (*SubmissionDetailResponse, error) {
	sub, err := s.repo.GetSubmissionByIDAndUser(id, userID, userEmail)
	if err != nil {
		return nil, utils.NewAppError(404, "NOT_FOUND", "Submission tidak ditemukan")
	}

	return &SubmissionDetailResponse{
		ID:              sub.ID,
		SurveyID:        sub.SurveyID,
		RespondentName:  sub.RespondentName,
		RespondentEmail: sub.RespondentEmail,
		MealsData:       json.RawMessage(sub.MealsData),
		MissingFoods:    json.RawMessage(sub.MissingFoods),
		DailyTotal: DailyTotal{
			Energy:  sub.TotalEnergy,
			Protein: sub.TotalProtein,
			Carbs:   sub.TotalCarbs,
			Fat:     sub.TotalFat,
		},
		SubmittedAt: sub.SubmittedAt.Format("2006-01-02 15:04:05"),
		EditedAt:    formatOptionalTime(sub.EditedAt),
	}, nil
}

// calculateTotals - menghitung total nutrisi per meal dan per hari (server-side validation)
func (s *submissionService) calculateTotals(req *SubmitSurveyRequest) error {
	var dailyEnergy, dailyProtein, dailyCarbs, dailyFat float64

	for i := range req.MealsData {
		var mealEnergy, mealProtein, mealCarbs, mealFat float64
		for j := range req.MealsData[i].Foods {
			energy, protein, carbs, fat, err := s.calculateFoodNutrients(req.MealsData[i].Foods[j])
			if err != nil {
				return err
			}
			req.MealsData[i].Foods[j].Nutrients = NutrientValues{
				Energy:  energy,
				Protein: protein,
				Carbs:   carbs,
				Fat:     fat,
			}
			mealEnergy += energy
			mealProtein += protein
			mealCarbs += carbs
			mealFat += fat

			// Hitung nutrisi bahan tambahan (Step 4: additionals) yang memiliki FoodID valid
			for _, add := range req.MealsData[i].Foods[j].Additionals {
				if add.FoodID == "" || add.AmountValue <= 0 {
					continue
				}
				gram := additionalToGram(add.AmountValue, add.Unit)
				if gram <= 0 {
					continue
				}
				ae, ap, ac, af, addErr := s.calculateNutrientsByFoodID(add.FoodID, gram)
				if addErr != nil {
					continue // abaikan jika food_id tambahan tidak ditemukan agar submit tidak gagal
				}
				mealEnergy += ae
				mealProtein += ap
				mealCarbs += ac
				mealFat += af
			}
		}

		// Update meal totals
		req.MealsData[i].MealTotal = DailyTotal{
			Energy:  mealEnergy,
			Protein: mealProtein,
			Carbs:   mealCarbs,
			Fat:     mealFat,
		}

		dailyEnergy += mealEnergy
		dailyProtein += mealProtein
		dailyCarbs += mealCarbs
		dailyFat += mealFat
	}

	// Hitung nutrisi item manual (missing_foods) yang meminjam makanan acuan dari database
	for i := range req.MissingFoods {
		mf := &req.MissingFoods[i]
		if mf.EquivalentFoodID == "" || mf.EstimatedGram <= 0 {
			continue
		}
		me, mp, mc, mfFat, mfErr := s.calculateNutrientsByFoodID(mf.EquivalentFoodID, mf.EstimatedGram)
		if mfErr != nil {
			continue
		}
		dailyEnergy += me
		dailyProtein += mp
		dailyCarbs += mc
		dailyFat += mfFat
	}

	// Update daily totals
	req.DailyTotal = DailyTotal{
		Energy:  dailyEnergy,
		Protein: dailyProtein,
		Carbs:   dailyCarbs,
		Fat:     dailyFat,
	}
	return nil
}

// calculateFoodNutrients - hitung energi/protein/karbo/lemak satu item makanan.
// Makanan "missing-" (tidak ada di database) memakai nilai gizi yang dikirim frontend apa adanya,
// selebihnya diambil dari nilai per 100g di database lalu diskalakan sesuai berat porsi
func (s *submissionService) calculateFoodNutrients(food FoodData) (float64, float64, float64, float64, error) {
	if food.FoodID == "" || strings.HasPrefix(food.FoodID, "missing-") {
		return food.Nutrients.Energy, food.Nutrients.Protein, food.Nutrients.Carbs, food.Nutrients.Fat, nil
	}
	return s.calculateNutrientsByFoodID(food.FoodID, food.PortionGram)
}

// calculateNutrientsByFoodID mengambil nilai gizi per 100g dari DB dan menskalakannya ke gram.
func (s *submissionService) calculateNutrientsByFoodID(foodID string, gram float64) (float64, float64, float64, float64, error) {
	if s.foodRepo == nil {
		return 0, 0, 0, 0, errors.New("food repository tidak tersedia")
	}

	if _, err := s.foodRepo.GetFoodByID(foodID); err != nil {
		return 0, 0, 0, 0, errors.New("makanan tidak ditemukan di database")
	}

	nutrients, err := s.foodRepo.GetNutrientsByFoodID(foodID)
	if err != nil {
		return 0, 0, 0, 0, errors.New("gagal mengambil nutrisi makanan")
	}

	var energyPer100, proteinPer100, carbsPer100, fatPer100 float64
	for _, nutrient := range nutrients {
		switch strings.ToLower(nutrient.NutrientType.Code) {
		case "energy", "calories", "calorie", "energy_kcal":
			energyPer100 = nutrient.ValuePer100g
		case "protein":
			proteinPer100 = nutrient.ValuePer100g
		case "carbs", "carbohydrate", "carbohydrates":
			carbsPer100 = nutrient.ValuePer100g
		case "fat", "total_fat":
			fatPer100 = nutrient.ValuePer100g
		}
	}

	factor := gram / 100
	return energyPer100 * factor, proteinPer100 * factor, carbsPer100 * factor, fatPer100 * factor, nil
}

// additionalToGram mengonversi satuan URT bahan tambahan ke perkiraan gram.
func additionalToGram(value float64, unit string) float64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "g", "gram", "gr":
		return value
	case "ml":
		return value
	case "mg":
		return value / 1000
	case "sdt", "sendok teh":
		return value * 5
	case "sdm", "sendok makan":
		return value * 15
	case "gelas", "cup":
		return value * 240
	default:
		// porsi, bungkus, buah, butir, potong -> estimasi 15g per unit standar pelengkap
		return value * 15
	}
}

// ExportSubmissionsCSV - generate CSV untuk export data survey (paginasi penuh + additionals & missing_foods)
func (s *submissionService) ExportSubmissionsCSV(surveyID string) ([]byte, string, error) {
	const pageSize = 500
	var allSubmissions []SurveySubmission
	for page := 1; ; page++ {
		batch, _, err := s.repo.ListSubmissionsBySurvey(surveyID, page, pageSize)
		if err != nil {
			return nil, "", err
		}
		allSubmissions = append(allSubmissions, batch...)
		if len(batch) < pageSize {
			break
		}
	}

	var buf strings.Builder
	writer := csv.NewWriter(&buf)

	// Header
	writer.Write([]string{"SubmissionID", "Respondent", "Meal", "Food", "Portion(g)", "Energy", "Protein", "Carbs", "Fat", "Additionals", "MissingFoods", "SubmittedAt"})

	for _, sub := range allSubmissions {
		var meals []MealData
		_ = json.Unmarshal([]byte(sub.MealsData), &meals)

		var missing []MissingFoodData
		_ = json.Unmarshal([]byte(sub.MissingFoods), &missing)
		missingParts := make([]string, 0, len(missing))
		for _, mf := range missing {
			if strings.TrimSpace(mf.Name) != "" {
				missingParts = append(missingParts, describeMissingFood(mf))
			}
		}
		missingStr := strings.Join(missingParts, "; ")

		if len(meals) == 0 && missingStr != "" {
			writer.Write([]string{
				sub.ID,
				sub.RespondentName,
				"-",
				"-",
				"0.00",
				"0.00",
				"0.00",
				"0.00",
				"0.00",
				"",
				missingStr,
				sub.SubmittedAt.Format("2006-01-02 15:04:05"),
			})
			continue
		}

		for _, m := range meals {
			for _, f := range m.Foods {
				addParts := make([]string, 0, len(f.Additionals))
				for _, add := range f.Additionals {
					if strings.TrimSpace(add.Name) != "" {
						if add.Amount != "" {
							addParts = append(addParts, fmt.Sprintf("%s (%s)", add.Name, add.Amount))
						} else if add.AmountValue > 0 {
							addParts = append(addParts, fmt.Sprintf("%s (%.4g %s)", add.Name, add.AmountValue, add.Unit))
						} else {
							addParts = append(addParts, add.Name)
						}
					}
				}
				writer.Write([]string{
					sub.ID,
					sub.RespondentName,
					m.Name,
					f.FoodName,
					fmt.Sprintf("%.2f", f.PortionGram),
					fmt.Sprintf("%.2f", f.Nutrients.Energy),
					fmt.Sprintf("%.2f", f.Nutrients.Protein),
					fmt.Sprintf("%.2f", f.Nutrients.Carbs),
					fmt.Sprintf("%.2f", f.Nutrients.Fat),
					strings.Join(addParts, "; "),
					missingStr,
					sub.SubmittedAt.Format("2006-01-02 15:04:05"),
				})
			}
		}
	}

	writer.Flush()
	filename := fmt.Sprintf("export-survey-%s-%s.csv", surveyID, time.Now().Format("20060102"))

	return []byte(buf.String()), filename, nil
}

// ensureSurveyOpen - survey harus ada, aktif, dan dalam rentang tanggal.
// Dipakai saat submit maupun edit: setelah periode survey berakhir data sudah
// diolah peneliti, jadi laporan tidak boleh berubah lagi.
func (s *submissionService) ensureSurveyOpen(surveyID string) error {
	surv, err := s.surveyRepo.GetSurveyByID(surveyID)
	if err != nil {
		return utils.NewAppError(404, "NOT_FOUND", "Survey tidak ditemukan")
	}
	if surv.Status != "active" {
		return utils.NewAppError(403, "SURVEY_NOT_ACTIVE", "Survey tidak aktif")
	}
	now := time.Now()
	if surv.StartDate != nil && now.Before(*surv.StartDate) {
		return utils.NewAppError(403, "SURVEY_NOT_STARTED", "Survey belum dimulai")
	}
	if surv.EndDate != nil && now.After(*surv.EndDate) {
		return utils.NewAppError(403, "SURVEY_ENDED", "Survey sudah berakhir")
	}
	return nil
}

// validateRecallContent - aturan isi recall yang sama untuk submit & edit.
func validateRecallContent(req *SubmitSurveyRequest) error {
	hasFood := false
	for _, meal := range req.MealsData {
		if len(meal.Foods) == 0 {
			continue
		}
		hasFood = true
		for _, food := range meal.Foods {
			if food.PortionGram <= 0 || food.PortionGram > 10000 {
				return errors.New("semua makanan harus memiliki porsi valid (antara 1 hingga 10.000 gram)")
			}
		}
	}
	if !hasFood && len(req.MissingFoods) == 0 {
		return errors.New("minimal 1 makanan harus diisi sebelum submit")
	}
	for i := range req.MissingFoods {
		mf := &req.MissingFoods[i]
		mf.Name = strings.TrimSpace(mf.Name)
		if mf.EstimatedGram < 0 || mf.EstimatedGram > 10000 {
			return errors.New("estimasi berat makanan manual harus valid (0 hingga 10.000 gram)")
		}
	}
	return nil
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format("2006-01-02 15:04:05")
	return &v
}

// UpdateMySubmission - responden memperbaiki hasil recall yang sudah dikirim.
// Kepemilikan dicek lewat participant/email (anti-IDOR, sama seperti detail),
// lalu gizi dihitung ulang di server — nilai dari client tidak dipercaya.
func (s *submissionService) UpdateMySubmission(id string, req SubmitSurveyRequest, userID, userEmail string) (*SubmissionResponse, error) {
	if userID == "" {
		return nil, utils.NewAppError(401, "UNAUTHORIZED", "Login diperlukan")
	}
	sub, err := s.repo.GetSubmissionByIDAndUser(id, userID, userEmail)
	if err != nil {
		return nil, utils.NewAppError(404, "NOT_FOUND", "Submission tidak ditemukan")
	}
	if err := s.ensureSurveyOpen(sub.SurveyID); err != nil {
		if appErr, ok := err.(*utils.AppError); ok && appErr.StatusCode == 403 {
			return nil, utils.NewAppError(403, "SUBMISSION_LOCKED", "Periode survey sudah selesai, hasil recall tidak bisa diubah lagi")
		}
		return nil, err
	}

	// Identitas laporan dikunci ke data lama, bukan body request.
	req.SurveyID = sub.SurveyID
	if len(req.MealsData) == 0 && len(req.MissingFoods) == 0 {
		return nil, errors.New("minimal 1 waktu makan atau catatan makanan harus diisi")
	}
	if err := validateRecallContent(&req); err != nil {
		return nil, err
	}
	if err := s.calculateTotals(&req); err != nil {
		return nil, err
	}

	mealsJSON, err := json.Marshal(req.MealsData)
	if err != nil {
		return nil, errors.New("gagal memproses data makanan")
	}
	missingJSON, _ := json.Marshal(req.MissingFoods)

	now := time.Now()
	sub.MealsData = string(mealsJSON)
	sub.MissingFoods = string(missingJSON)
	sub.TotalEnergy = req.DailyTotal.Energy
	sub.TotalProtein = req.DailyTotal.Protein
	sub.TotalCarbs = req.DailyTotal.Carbs
	sub.TotalFat = req.DailyTotal.Fat
	sub.EditedAt = &now

	if err := s.repo.UpdateSubmission(sub); err != nil {
		return nil, errors.New("gagal menyimpan perubahan recall")
	}

	return &SubmissionResponse{
		SubmissionID: sub.ID,
		Message:      "Hasil recall berhasil diperbarui",
		DailyTotal:   &req.DailyTotal,
	}, nil
}

// SaveDraft - simpan/timpa draft recall milik user untuk satu survey.
func (s *submissionService) SaveDraft(userID, surveyID string, data json.RawMessage) (*DraftResponse, error) {
	if userID == "" {
		return nil, utils.NewAppError(401, "UNAUTHORIZED", "Login diperlukan")
	}
	surveyID = strings.TrimSpace(surveyID)
	if surveyID == "" {
		return nil, utils.NewAppError(400, "VALIDATION_ERROR", "survey_id wajib diisi")
	}
	if len(data) == 0 || len(data) > maxDraftBytes {
		return nil, utils.NewAppError(400, "VALIDATION_ERROR", "Ukuran draft tidak valid")
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, utils.NewAppError(400, "VALIDATION_ERROR", "Format draft tidak valid")
	}
	// Draft hanya untuk survey yang memang diikuti user.
	if _, err := s.surveyRepo.GetParticipantBySurveyAndUser(surveyID, userID); err != nil {
		return nil, utils.NewAppError(403, "NOT_JOINED", "Anda belum bergabung ke survey ini")
	}

	draft := &RecallDraft{
		ID:       uuid.New().String(),
		UserID:   userID,
		SurveyID: surveyID,
		Data:     string(data),
	}
	if err := s.repo.UpsertDraft(draft); err != nil {
		return nil, errors.New("gagal menyimpan draft")
	}
	return &DraftResponse{
		SurveyID:  surveyID,
		UpdatedAt: draft.UpdatedAt.Format(time.RFC3339),
	}, nil
}

// GetDraft - ambil draft recall milik user untuk satu survey.
func (s *submissionService) GetDraft(userID, surveyID string) (*DraftResponse, error) {
	draft, err := s.repo.GetDraft(userID, surveyID)
	if err != nil {
		return nil, utils.NewAppError(404, "NOT_FOUND", "Draft tidak ditemukan")
	}
	return &DraftResponse{
		SurveyID:  draft.SurveyID,
		Data:      json.RawMessage(draft.Data),
		UpdatedAt: draft.UpdatedAt.Format(time.RFC3339),
	}, nil
}

// ListDrafts - daftar draft milik user (tanpa isi), untuk penanda di daftar survey.
func (s *submissionService) ListDrafts(userID string) ([]DraftResponse, error) {
	drafts, err := s.repo.ListDraftsByUser(userID)
	if err != nil {
		return nil, err
	}
	resp := make([]DraftResponse, len(drafts))
	for i, d := range drafts {
		resp[i] = DraftResponse{SurveyID: d.SurveyID, UpdatedAt: d.UpdatedAt.Format(time.RFC3339)}
	}
	return resp, nil
}

// DeleteDraft - buang draft milik user untuk satu survey.
func (s *submissionService) DeleteDraft(userID, surveyID string) error {
	return s.repo.DeleteDraft(userID, surveyID)
}

// describeMissingFood - "Nama (≈150 g, Lauk Hewani)" untuk kolom CSV.
func describeMissingFood(mf MissingFoodData) string {
	details := make([]string, 0, 2)
	if mf.EstimatedGram > 0 {
		unit := "g"
		if mf.FoodType == "drink" {
			unit = "ml"
		}
		details = append(details, fmt.Sprintf("≈%.4g %s", mf.EstimatedGram, unit))
	}
	if strings.TrimSpace(mf.CategoryName) != "" {
		details = append(details, strings.TrimSpace(mf.CategoryName))
	}
	// Sertakan acuan foto setara agar peneliti tahu dasar estimasi porsinya.
	if strings.TrimSpace(mf.EquivalentFoodName) != "" {
		ref := "setara " + strings.TrimSpace(mf.EquivalentFoodName)
		if strings.TrimSpace(mf.PortionLabel) != "" {
			ref += " porsi " + strings.TrimSpace(mf.PortionLabel)
		}
		details = append(details, ref)
	}
	if len(details) == 0 {
		return mf.Name
	}
	return fmt.Sprintf("%s (%s)", mf.Name, strings.Join(details, ", "))
}
