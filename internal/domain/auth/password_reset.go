package auth

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"atlas_food/internal/pkg/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	// resetMaxFailures - batas tebakan salah per email sebelum dikunci. Tanggal lahir
	// hanya punya puluhan ribu kemungkinan, jadi tanpa batas per akun ia bisa ditebak
	// dengan brute force (rate limit per IP saja mudah diakali dengan banyak IP).
	resetMaxFailures = 5
	resetLockoutTTL  = 30 * time.Minute
)

// PasswordResetAttempt - hitungan tebakan gagal per email (huruf kecil).
// Dikunci per email, bukan per user, supaya email yang tidak terdaftar pun
// berperilaku sama dan endpoint ini tidak bisa dipakai menebak siapa yang terdaftar.
type PasswordResetAttempt struct {
	Email       string     `gorm:"type:varchar(255);primaryKey"`
	FailedCount int        `gorm:"not null;default:0"`
	LockedUntil *time.Time
	UpdatedAt   time.Time
}

func (PasswordResetAttempt) TableName() string { return "password_reset_attempts" }

// ResetPasswordRequest - DTO POST /auth/reset-password
// Verifikasi identitas memakai email + tanggal lahir yang diisi saat registrasi/profil.
type ResetPasswordRequest struct {
	Email       string `json:"email" binding:"required,email"`
	BirthDate   string `json:"birth_date" binding:"required"` // format "2006-01-02"
	NewPassword string `json:"new_password" binding:"required,min=8"`
}

// PasswordResetHandler - dipisah dari Handler utama agar Service auth yang sudah
// dipakai banyak tempat tidak perlu berubah kontraknya.
type PasswordResetHandler struct {
	db *gorm.DB
}

func NewPasswordResetHandler(db *gorm.DB) *PasswordResetHandler {
	return &PasswordResetHandler{db: db}
}

// errResetMismatch - satu pesan untuk semua kegagalan verifikasi (email tidak ada,
// tanggal lahir salah/kosong, akun admin) agar penyerang tidak bisa membedakannya.
const errResetMismatch = "Email atau tanggal lahir tidak cocok. Jika akun Anda belum mengisi tanggal lahir, hubungi admin."

// ResetPassword - POST /auth/reset-password
func (h *PasswordResetHandler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ValidationErrorResponse(c, "Data tidak valid: email, tanggal lahir, dan kata sandi baru (minimal 8 karakter) wajib diisi")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	birth, err := time.Parse("2006-01-02", strings.TrimSpace(req.BirthDate))
	if err != nil {
		utils.ValidationErrorResponse(c, "Format tanggal lahir tidak valid")
		return
	}

	// Cek kunci lebih dulu; kunci yang sudah lewat dibersihkan agar hitungan mulai dari nol.
	var attempt PasswordResetAttempt
	err = h.db.Where("email = ?", email).First(&attempt).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("[reset-password] gagal baca percobaan: %v", err)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
		return
	}
	if err == nil && attempt.LockedUntil != nil {
		if time.Now().Before(*attempt.LockedUntil) {
			utils.ErrorResponse(c, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS",
				"Terlalu banyak percobaan gagal. Coba lagi dalam 30 menit atau hubungi admin.")
			return
		}
		if err := h.db.Where("email = ?", email).Delete(&PasswordResetAttempt{}).Error; err != nil {
			log.Printf("[reset-password] gagal reset percobaan: %v", err)
		}
	}

	var user User
	findErr := h.db.Where("LOWER(email) = ? AND is_active = ?", email, true).First(&user).Error
	if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
		log.Printf("[reset-password] gagal cari user: %v", findErr)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
		return
	}

	// Akun admin tidak boleh direset lewat jalur ini: nilainya tinggi dan tanggal
	// lahir bukan faktor yang cukup kuat untuk melindunginya.
	matched := findErr == nil &&
		user.Role != "admin" &&
		user.BirthDate != nil &&
		user.BirthDate.Format("2006-01-02") == birth.Format("2006-01-02")
	if !matched {
		h.recordFailure(email)
		utils.ErrorResponse(c, http.StatusBadRequest, "VERIFICATION_FAILED", errResetMismatch)
		return
	}

	hashed, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses kata sandi")
		return
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", user.ID).
			Updates(map[string]interface{}{"password_hash": hashed, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		// Sesi lama di semua perangkat dicabut, sama seperti ganti password biasa.
		if err := tx.Where("user_id = ?", user.ID).Delete(&RefreshToken{}).Error; err != nil {
			return err
		}
		return tx.Where("email = ?", email).Delete(&PasswordResetAttempt{}).Error
	})
	if err != nil {
		log.Printf("[reset-password] gagal reset: %v", err)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal mengatur ulang kata sandi")
		return
	}
	utils.SuccessResponse(c, gin.H{"message": "Kata sandi berhasil diperbarui. Silakan masuk dengan kata sandi baru."})
}

// recordFailure menambah hitungan gagal secara atomik (satu statement) dan mengunci
// email bila batas tercapai. Dua tebakan bersamaan tidak bisa saling menimpa hitungan.
func (h *PasswordResetHandler) recordFailure(email string) {
	now := time.Now()
	err := h.db.Exec(`
		INSERT INTO password_reset_attempts (email, failed_count, updated_at) VALUES (?, 1, ?)
		ON DUPLICATE KEY UPDATE
			failed_count = failed_count + 1,
			locked_until = IF(failed_count >= ?, ?, locked_until),
			updated_at = ?`,
		email, now, resetMaxFailures, now.Add(resetLockoutTTL), now).Error
	if err != nil {
		log.Printf("[reset-password] gagal catat percobaan: %v", err)
	}
}
