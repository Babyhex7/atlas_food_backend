package ai

import (
	"atlas_food/internal/domain/submission"
	"atlas_food/internal/pkg/groq"
	"atlas_food/internal/pkg/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service - business logic AI analysis & interactive assistant
type Service interface {
	AnalyzeNutrition(userID string, req NutritionAnalysisRequest) (*NutritionAnalysisResult, error)
	AskAssistant(ctx context.Context, req AssistantRequest) (*AssistantResponse, error)
}

type service struct {
	repo Repository
	groq *groq.Client
}

// NewService - buat service AI
func NewService(repo Repository, groqClient *groq.Client) Service {
	return &service{repo: repo, groq: groqClient}
}

// AnalyzeNutrition - analisis gizi sebuah submission memakai Groq.
// Memastikan submission memang milik user yang meminta, lalu memakai hasil lama bila sudah pernah dianalisis
func (s *service) AnalyzeNutrition(userID string, req NutritionAnalysisRequest) (*NutritionAnalysisResult, error) {
	if req.SubmissionID == "" {
		return nil, utils.NewAppError(http.StatusBadRequest, "VALIDATION_ERROR", "submission_id wajib diisi")
	}

	sub, err := s.repo.GetSubmissionByID(req.SubmissionID)
	if err != nil {
		return nil, utils.NewAppError(http.StatusNotFound, "NOT_FOUND", "Submission not found or access denied")
	}

	if sub.ParticipantID == nil || *sub.ParticipantID == "" {
		return nil, utils.NewAppError(http.StatusNotFound, "NOT_FOUND", "Submission not found or access denied")
	}

	participant, err := s.repo.GetParticipantByID(*sub.ParticipantID)
	if err != nil || participant.UserID != userID {
		return nil, utils.NewAppError(http.StatusNotFound, "NOT_FOUND", "Submission not found or access denied")
	}

	if cached, err := s.repo.FindBySubmissionID(req.SubmissionID); err == nil {
		var cachedData NutritionAnalysisData
		if err := json.Unmarshal([]byte(cached.RawResponse), &cachedData); err == nil {
			return &NutritionAnalysisResult{Source: "cache", Data: cachedData}, nil
		}
	}

	inputPayload := GroqInput{
		SubmissionID:   sub.ID,
		SurveyID:       sub.SurveyID,
		RespondentName: sub.RespondentName,
		MealsData:      json.RawMessage(sub.MealsData),
		MissingFoods:   json.RawMessage(sub.MissingFoods),
		DailyTotal: submission.DailyTotal{
			Energy:  sub.TotalEnergy,
			Protein: sub.TotalProtein,
			Carbs:   sub.TotalCarbs,
			Fat:     sub.TotalFat,
		},
	}

	var gender *string
	var birthDate *time.Time
	if demo, err := s.repo.GetUserDemographics(userID); err == nil && demo != nil {
		gender = demo.Gender
		birthDate = demo.BirthDate
	}
	akgRef := LookupAKGPMK2019(gender, birthDate, time.Now())

	catalogHint := ""
	if foodNames, err := s.repo.ListCatalogFoodNames(30); err == nil && len(foodNames) > 0 {
		catalogHint = fmt.Sprintf("\n\nKATALOG MAKANAN TERSEDIA (prioritaskan ini untuk recommended_foods bila relevan):\n%s", strings.Join(foodNames, ", "))
	}

	payloadBytes, _ := json.MarshalIndent(inputPayload, "", "  ")
	// Prompt ini hanya menjelaskan BENTUK INPUT. Skema output, bahasa, dan angka
	// rujukan AKG dipegang groq.Client agar satu tempat saja yang mendefinisikannya.
	systemPrompt := `INPUT adalah satu submission food recall 24 jam:
- meals_data: daftar waktu makan beserta makanan dan porsinya
- missing_foods: makanan yang dilaporkan responden tapi belum ada di database (boleh kosong)
- daily_total: total energi (kkal), protein (g), karbohidrat (g), lemak (g) sehari

Analisis daily_total terhadap angka rujukan AKG, lalu perhatikan pola meals_data
(waktu makan yang terlewat, keragaman bahan) saat menyusun rekomendasi.` + catalogHint
	result, err := s.groq.AnalyzeWithAKG(systemPrompt, string(payloadBytes), &groq.AKGSpec{
		GroupLabel: akgRef.GroupLabel,
		EnergyKcal: akgRef.EnergyKcal,
		ProteinG:   akgRef.ProteinG,
		CarbsG:     akgRef.CarbsG,
		FatG:       akgRef.FatG,
		Source:     akgRef.Source,
	})
	if err != nil {
		if appErr, ok := err.(*utils.AppError); ok {
			return nil, appErr
		}
		return nil, utils.NewAppError(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "AI service temporarily unavailable, please try again")
	}

	inputBytes, _ := json.Marshal(inputPayload)
	var analysisData NutritionAnalysisData
	if err := json.Unmarshal([]byte(result.Content), &analysisData); err != nil {
		return nil, utils.NewAppError(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "AI response tidak valid")
	}

	log := &AIResultLog{
		ID:            uuid.New().String(),
		SubmissionID:  req.SubmissionID,
		InputPayload:  string(inputBytes),
		RawResponse:   result.Content,
		OverallStatus: analysisData.OverallStatus,
		ModelUsed:     result.ModelUsed,
		TokenUsed:     result.TokenUsed,
		LatencyMs:     result.LatencyMs,
	}

	if err := s.repo.Save(log); err != nil {
		return nil, errors.New("gagal menyimpan hasil AI")
	}

	return &NutritionAnalysisResult{Source: "groq", Data: analysisData}, nil
}

// AskAssistant - merespons pertanyaan responden per-step dengan panduan URT dan ekstraksi makanan
func (s *service) AskAssistant(ctx context.Context, req AssistantRequest) (*AssistantResponse, error) {
	if req.UserQuery == "" {
		return nil, utils.NewAppError(http.StatusBadRequest, "VALIDATION_ERROR", "user_query wajib diisi")
	}
	if req.Step == "" {
		req.Step = AssistantStepPortion
	}

	systemPrompt := buildAssistantSystemPrompt(req.Step)
	userPrompt := buildAssistantUserPrompt(req)

	// Jika client Groq tidak terkonfigurasi, langsung gunakan heuristic fallback
	if s.groq == nil {
		log.Println("⚠️ Groq client nil, menggunakan heuristic fallback untuk AI Assistant")
		return fallbackHeuristicAssistant(req), nil
	}

	res, err := s.groq.Complete(ctx, systemPrompt, userPrompt, 0.3, true)
	if err != nil {
		log.Printf("⚠️ Gagal memanggil Groq LLM (%v), menggunakan heuristic fallback untuk AI Assistant", err)
		return fallbackHeuristicAssistant(req), nil
	}

	parsed, err := parseAssistantResponse(res.Content)
	if err != nil {
		log.Printf("⚠️ Gagal parse JSON Groq (%v), respon mentah: %s. Fallback ke heuristic", err, res.Content)
		return fallbackHeuristicAssistant(req), nil
	}

	// Normalisasi: jika response tidak ada penjelasan, isi fallback
	if parsed.Explanation == "" {
		parsed.Explanation = fallbackHeuristicAssistant(req).Explanation
	}

	return parsed, nil
}
