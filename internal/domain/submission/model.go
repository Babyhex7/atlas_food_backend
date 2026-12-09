package submission

import (
	"time"
)

// SurveySubmission - model untuk tabel survey_submissions
// Menyimpan hasil recall makanan dari responden
type SurveySubmission struct {
	ID              string    `gorm:"type:char(36);primaryKey;default:(UUID())" json:"id"`
	LocalID         *string   `gorm:"type:varchar(36);uniqueIndex" json:"local_id,omitempty"`
	SurveyID        string    `gorm:"type:char(36);not null;index" json:"survey_id"`
	ParticipantID   *string   `gorm:"type:char(36);index" json:"participant_id"`
	RespondentName  string    `gorm:"type:varchar(255)" json:"respondent_name"`
	RespondentEmail string    `gorm:"type:varchar(255)" json:"respondent_email"`
	MealsData       string    `gorm:"type:json;not null" json:"meals_data"`    // JSON string
	MissingFoods    string    `gorm:"type:json" json:"missing_foods"`         // JSON string
	TotalEnergy     float64   `gorm:"type:decimal(10,2);default:0" json:"total_energy"`
	TotalProtein    float64   `gorm:"type:decimal(10,2);default:0" json:"total_protein"`
	TotalCarbs      float64   `gorm:"type:decimal(10,2);default:0" json:"total_carbs"`
	TotalFat        float64   `gorm:"type:decimal(10,2);default:0" json:"total_fat"`
	SubmittedAt     time.Time  `gorm:"not null" json:"submitted_at"`
	EditedAt        *time.Time `json:"edited_at,omitempty"` // terakhir diedit responden dari riwayat
	CreatedAt       time.Time  `json:"created_at"`
}

// TableName - nama tabel di database untuk model SurveySubmission
func (SurveySubmission) TableName() string {
	return "survey_submissions"
}

// RecallDraft - draft recall yang belum dikirim, satu per (user, survey).
// Data berisi state wizard frontend apa adanya (JSON), supaya responden bisa
// melanjutkan pengisian kapan pun dan dari perangkat mana pun.
type RecallDraft struct {
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	UserID    string    `gorm:"type:char(36);not null;uniqueIndex:uniq_draft_user_survey" json:"user_id"`
	SurveyID  string    `gorm:"type:char(36);not null;uniqueIndex:uniq_draft_user_survey;index" json:"survey_id"`
	Data      string    `gorm:"type:longtext;not null" json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName - nama tabel draft recall
func (RecallDraft) TableName() string {
	return "recall_drafts"
}
