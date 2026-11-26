package ai

import (
	"atlas_food/internal/domain/submission"
	"atlas_food/internal/domain/survey"
	"time"

	"gorm.io/gorm"
)

// UserDemographics menyimpan data demografi minimal user untuk lookup AKG PMK 28/2019.
type UserDemographics struct {
	Gender    *string
	BirthDate *time.Time
}

// Repository - operasi database untuk AI logs dan ownership check
type Repository interface {
	GetSubmissionByID(id string) (*submission.SurveySubmission, error)
	GetParticipantByID(id string) (*survey.SurveyParticipant, error)
	GetUserDemographics(userID string) (*UserDemographics, error)
	ListCatalogFoodNames(limit int) ([]string, error)
	FindBySubmissionID(submissionID string) (*AIResultLog, error)
	Save(log *AIResultLog) error
}

// repository - implementasi Repository AI di atas GORM
type repository struct {
	db *gorm.DB
}

// NewRepository - buat repository AI
func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// GetSubmissionByID - ambil satu submission survey berdasarkan ID (dipakai untuk cek kepemilikan)
func (r *repository) GetSubmissionByID(id string) (*submission.SurveySubmission, error) {
	var item submission.SurveySubmission
	if err := r.db.Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// GetParticipantByID - ambil peserta survey beserta data survey-nya
func (r *repository) GetParticipantByID(id string) (*survey.SurveyParticipant, error) {
	var item survey.SurveyParticipant
	if err := r.db.Preload("Survey").Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// FindBySubmissionID - cari log hasil analisis AI yang sudah pernah dibuat untuk sebuah submission (cache)
func (r *repository) FindBySubmissionID(submissionID string) (*AIResultLog, error) {
	var log AIResultLog
	if err := r.db.Where("submission_id = ?", submissionID).First(&log).Error; err != nil {
		return nil, err
	}
	return &log, nil
}

// Save - simpan log hasil analisis AI ke database
func (r *repository) Save(log *AIResultLog) error {
	return r.db.Create(log).Error
}

// GetUserDemographics - ambil gender dan birth_date user untuk perhitungan AKG PMK 28/2019
func (r *repository) GetUserDemographics(userID string) (*UserDemographics, error) {
	var row UserDemographics
	if err := r.db.Table("users").Select("gender, birth_date").Where("id = ?", userID).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// ListCatalogFoodNames - ambil contoh nama makanan aktif dari katalog untuk grounding rekomendasi LLM
func (r *repository) ListCatalogFoodNames(limit int) ([]string, error) {
	if limit <= 0 {
		limit = 30
	}
	var names []string
	if err := r.db.Table("foods").Where("is_active = ?", true).Order("created_at DESC").Limit(limit).Pluck("name", &names).Error; err != nil {
		return nil, err
	}
	return names, nil
}
