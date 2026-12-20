package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"atlas_food/internal/infra/mailer"
	"atlas_food/internal/pkg/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// passwordResetTTL - masa berlaku link reset. Pendek supaya link yang bocor
// (mis. email diteruskan) cepat tidak berguna.
const passwordResetTTL = 30 * time.Minute

// passwordResetCooldown - jarak minimum antar permintaan reset untuk satu akun.
const passwordResetCooldown = 60 * time.Second

// PasswordResetToken - token sekali pakai untuk reset password.
// Yang disimpan hanya hash SHA-256: kalau tabel bocor, token aslinya tidak bisa dipakai.
type PasswordResetToken struct {
	ID        uint       `gorm:"primaryKey;autoIncrement"`
	UserID    string     `gorm:"type:char(36);not null;index"`
	TokenHash string     `gorm:"type:char(64);not null;uniqueIndex"`
	ExpiresAt time.Time  `gorm:"not null"`
	UsedAt    *time.Time
	CreatedAt time.Time
}

func (PasswordResetToken) TableName() string { return "password_reset_tokens" }

// ForgotPasswordRequest - DTO POST /auth/forgot-password
type ForgotPasswordRequest struct {
	Email string `json:"email" binding:"required,email"`
}

// ResetPasswordRequest - DTO POST /auth/reset-password
type ResetPasswordRequest struct {
	Token       string `json:"token" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=8"`
}

// PasswordResetHandler - dipisah dari Handler utama agar Service auth yang sudah
// dipakai banyak tempat tidak perlu berubah kontraknya.
type PasswordResetHandler struct {
	db          *gorm.DB
	mail        mailer.Mailer
	frontendURL string
}

func NewPasswordResetHandler(db *gorm.DB, mail mailer.Mailer, frontendURL string) *PasswordResetHandler {
	return &PasswordResetHandler{db: db, mail: mail, frontendURL: strings.TrimRight(frontendURL, "/")}
}

// genericForgotMessage - respons yang sama untuk email terdaftar maupun tidak,
// supaya endpoint ini tidak bisa dipakai menebak email siapa saja yang terdaftar.
const genericForgotMessage = "Jika email terdaftar, link untuk mengatur ulang kata sandi sudah dikirim. Periksa kotak masuk atau folder spam."

// ForgotPassword - POST /auth/forgot-password
func (h *PasswordResetHandler) ForgotPassword(c *gin.Context) {
	var req ForgotPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ValidationErrorResponse(c, "Email tidak valid")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))

	var user User
	err := h.db.Where("LOWER(email) = ? AND is_active = ?", email, true).First(&user).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Printf("[reset-password] gagal cari user: %v", err)
			utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
			return
		}
		utils.SuccessResponse(c, gin.H{"message": genericForgotMessage})
		return
	}

	// Jeda per email: tanpa ini, orang lain bisa terus meminta reset untuk email
	// korban sehingga link yang baru diterima korban selalu dibatalkan (dan kotak
	// masuknya dibanjiri). Respons tetap generik agar tidak membocorkan apa pun.
	var recent int64
	if err := h.db.Model(&PasswordResetToken{}).
		Where("user_id = ? AND used_at IS NULL AND created_at > ?", user.ID, time.Now().Add(-passwordResetCooldown)).
		Count(&recent).Error; err != nil {
		log.Printf("[reset-password] gagal cek jeda: %v", err)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
		return
	}
	if recent > 0 {
		utils.SuccessResponse(c, gin.H{"message": genericForgotMessage})
		return
	}

	rawToken, err := randomToken()
	if err != nil {
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
		return
	}
	now := time.Now()
	err = h.db.Transaction(func(tx *gorm.DB) error {
		// Hanya link terakhir yang berlaku: token lama yang belum dipakai dibatalkan.
		if err := tx.Model(&PasswordResetToken{}).
			Where("user_id = ? AND used_at IS NULL", user.ID).
			Update("used_at", now).Error; err != nil {
			return err
		}
		return tx.Create(&PasswordResetToken{
			UserID:    user.ID,
			TokenHash: utils.HashSHA256(rawToken),
			ExpiresAt: now.Add(passwordResetTTL),
		}).Error
	})
	if err != nil {
		log.Printf("[reset-password] gagal simpan token: %v", err)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses permintaan")
		return
	}

	link := fmt.Sprintf("%s/reset-password?token=%s", h.frontendURL, url.QueryEscape(rawToken))
	body := fmt.Sprintf(
		"Halo %s,\n\nKami menerima permintaan untuk mengatur ulang kata sandi akun Atlas Makananku Anda.\n"+
			"Buka link berikut dalam 30 menit:\n\n%s\n\n"+
			"Jika Anda tidak meminta ini, abaikan email ini; kata sandi Anda tidak berubah.\n\nSalam,\nTim Atlas Makananku",
		user.Name, link)

	// Kirim di goroutine agar SMTP yang lambat tidak membuat request menggantung
	// dan selisih waktu respons antara email terdaftar/tidak tetap kecil (sisa
	// selisih beberapa ms dari query DB dibatasi oleh rate limit per IP).
	go func(to string) {
		if err := h.mail.Send(to, "Atur ulang kata sandi Atlas Makananku", body); err != nil {
			log.Printf("[reset-password] gagal kirim email: %v", err)
		}
	}(user.Email)

	utils.SuccessResponse(c, gin.H{"message": genericForgotMessage})
}

// ResetPassword - POST /auth/reset-password
func (h *PasswordResetHandler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.ValidationErrorResponse(c, "Kata sandi baru minimal 8 karakter")
		return
	}
	tokenHash := utils.HashSHA256(strings.TrimSpace(req.Token))
	hashed, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal memproses kata sandi")
		return
	}

	errInvalid := errors.New("invalid")
	err = h.db.Transaction(func(tx *gorm.DB) error {
		var t PasswordResetToken
		if err := tx.Where("token_hash = ?", tokenHash).First(&t).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInvalid
			}
			return err
		}
		now := time.Now()
		if t.UsedAt != nil || now.After(t.ExpiresAt) {
			return errInvalid
		}
		// Tandai terpakai dengan syarat used_at masih NULL: dua request bersamaan
		// dengan token yang sama hanya akan berhasil satu kali.
		res := tx.Model(&PasswordResetToken{}).Where("id = ? AND used_at IS NULL", t.ID).Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errInvalid
		}
		if err := tx.Model(&User{}).Where("id = ?", t.UserID).
			Updates(map[string]interface{}{"password_hash": hashed, "updated_at": now}).Error; err != nil {
			return err
		}
		// Sesi lama di semua perangkat dicabut, sama seperti ganti password biasa.
		return tx.Where("user_id = ?", t.UserID).Delete(&RefreshToken{}).Error
	})
	if err != nil {
		if errors.Is(err, errInvalid) {
			utils.ErrorResponse(c, http.StatusBadRequest, "INVALID_TOKEN", "Link reset tidak valid atau sudah kedaluwarsa. Silakan minta link baru.")
			return
		}
		log.Printf("[reset-password] gagal reset: %v", err)
		utils.ErrorResponse(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Gagal mengatur ulang kata sandi")
		return
	}
	utils.SuccessResponse(c, gin.H{"message": "Kata sandi berhasil diperbarui. Silakan masuk dengan kata sandi baru."})
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
