package submission

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repository - interface untuk operasi database submission
type Repository interface {
	CreateSubmission(submission *SurveySubmission) error
	GetSubmissionByID(id string) (*SurveySubmission, error)
	FindByLocalID(localID string) (*SurveySubmission, error)
	ListSubmissionsBySurvey(surveyID string, page, limit int) ([]SurveySubmission, int64, error)
	ListSubmissionsByUserID(userID, userEmail string, page, limit int) ([]SurveySubmission, int64, error)
	GetSubmissionByIDAndUser(id, userID, userEmail string) (*SurveySubmission, error)
	DeleteSubmission(id string) error
	UpdateSubmission(submission *SurveySubmission) error

	// Draft recall (satu per user + survey)
	UpsertDraft(draft *RecallDraft) error
	GetDraft(userID, surveyID string) (*RecallDraft, error)
	ListDraftsByUser(userID string) ([]RecallDraft, error)
	DeleteDraft(userID, surveyID string) error
}

type submissionRepository struct {
	db *gorm.DB
}

// NewRepository - buat instance repository submission
func NewRepository(db *gorm.DB) Repository {
	return &submissionRepository{db: db}
}

// CreateSubmission - simpan hasil survey ke database
func (r *submissionRepository) CreateSubmission(submission *SurveySubmission) error {
	return r.db.Create(submission).Error
}

// GetSubmissionByID - ambil detail submission berdasarkan ID
func (r *submissionRepository) GetSubmissionByID(id string) (*SurveySubmission, error) {
	var submission SurveySubmission
	err := r.db.Where("id = ?", id).First(&submission).Error
	return &submission, err
}

// FindByLocalID - cari submission berdasarkan local_id (untuk idempotency check)
func (r *submissionRepository) FindByLocalID(localID string) (*SurveySubmission, error) {
	var submission SurveySubmission
	err := r.db.Where("local_id = ?", localID).First(&submission).Error
	if err != nil {
		return nil, err
	}
	return &submission, nil
}

// ListSubmissionsBySurvey - ambil semua submission untuk satu survey (admin)
func (r *submissionRepository) ListSubmissionsBySurvey(surveyID string, page, limit int) ([]SurveySubmission, int64, error) {
	var submissions []SurveySubmission
	var total int64

	query := r.db.Model(&SurveySubmission{}).Where("survey_id = ?", surveyID)
	query.Count(&total)

	offset := (page - 1) * limit
	err := query.Offset(offset).Limit(limit).Order("submitted_at DESC").Find(&submissions).Error

	return submissions, total, err
}

// ListSubmissionsByUserID - ambil semua submission milik user tertentu (respondent)
func (r *submissionRepository) ListSubmissionsByUserID(userID, userEmail string, page, limit int) ([]SurveySubmission, int64, error) {
	var submissions []SurveySubmission
	var total int64

	query := r.db.Model(&SurveySubmission{}).
		Joins("LEFT JOIN survey_participants ON survey_participants.id = survey_submissions.participant_id").
		Where("survey_participants.user_id = ? OR (survey_submissions.respondent_email = ? AND survey_submissions.respondent_email != '')", userID, userEmail)

	query.Count(&total)

	offset := (page - 1) * limit
	err := query.Offset(offset).Limit(limit).Order("survey_submissions.submitted_at DESC").Find(&submissions).Error

	return submissions, total, err
}

// GetSubmissionByIDAndUser - ambil 1 detail submission milik user tertentu (anti-IDOR)
func (r *submissionRepository) GetSubmissionByIDAndUser(id, userID, userEmail string) (*SurveySubmission, error) {
	var submission SurveySubmission
	err := r.db.Model(&SurveySubmission{}).
		Joins("LEFT JOIN survey_participants ON survey_participants.id = survey_submissions.participant_id").
		Where("survey_submissions.id = ? AND (survey_participants.user_id = ? OR (survey_submissions.respondent_email = ? AND survey_submissions.respondent_email != ''))", id, userID, userEmail).
		First(&submission).Error
	return &submission, err
}

// DeleteSubmission - hapus submission
func (r *submissionRepository) DeleteSubmission(id string) error {
	return r.db.Where("id = ?", id).Delete(&SurveySubmission{}).Error
}

// UpdateSubmission - simpan perubahan isi recall yang diedit responden.
// Kolom identitas (survey, participant, local_id, submitted_at) sengaja tidak
// ikut ditulis supaya edit tidak bisa memindahkan laporan ke survey lain.
func (r *submissionRepository) UpdateSubmission(submission *SurveySubmission) error {
	return r.db.Model(&SurveySubmission{}).
		Where("id = ?", submission.ID).
		Updates(map[string]interface{}{
			"meals_data":    submission.MealsData,
			"missing_foods": submission.MissingFoods,
			"total_energy":  submission.TotalEnergy,
			"total_protein": submission.TotalProtein,
			"total_carbs":   submission.TotalCarbs,
			"total_fat":     submission.TotalFat,
			"edited_at":     submission.EditedAt,
		}).Error
}

// UpsertDraft - buat atau timpa draft milik (user, survey).
func (r *submissionRepository) UpsertDraft(draft *RecallDraft) error {
	now := time.Now()
	draft.UpdatedAt = now
	if draft.CreatedAt.IsZero() {
		draft.CreatedAt = now
	}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "survey_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"data", "updated_at"}),
	}).Create(draft).Error
}

// GetDraft - ambil draft milik user untuk satu survey.
func (r *submissionRepository) GetDraft(userID, surveyID string) (*RecallDraft, error) {
	var draft RecallDraft
	err := r.db.Where("user_id = ? AND survey_id = ?", userID, surveyID).First(&draft).Error
	if err != nil {
		return nil, err
	}
	return &draft, nil
}

// ListDraftsByUser - semua draft milik user, tanpa isi data (cukup untuk penanda di daftar survey).
func (r *submissionRepository) ListDraftsByUser(userID string) ([]RecallDraft, error) {
	var drafts []RecallDraft
	err := r.db.Select("id", "user_id", "survey_id", "created_at", "updated_at").
		Where("user_id = ?", userID).
		Order("updated_at DESC").
		Find(&drafts).Error
	return drafts, err
}

// DeleteDraft - hapus draft milik (user, survey). Tidak error bila draft tidak ada.
func (r *submissionRepository) DeleteDraft(userID, surveyID string) error {
	return r.db.Where("user_id = ? AND survey_id = ?", userID, surveyID).Delete(&RecallDraft{}).Error
}
