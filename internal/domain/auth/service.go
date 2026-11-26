package auth

import (
	"atlas_food/internal/config"
	"atlas_food/internal/infra/storage"
	"atlas_food/internal/pkg/utils"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service - interface untuk business logic auth
type Service interface {
	Register(req RegisterRequest) (*AuthResponse, error)
	Login(req LoginRequest) (*AuthResponse, error)
	RefreshToken(refreshToken string) (*AuthResponse, error)
	GetProfile(userID string) (*ProfileResponse, error)
	UpdateProfile(userID string, req UpdateProfileRequest) (*ProfileResponse, error)
	ChangePassword(userID string, req ChangePasswordRequest) error
	UpdatePhoto(userID string, file *multipart.FileHeader) (*ProfileResponse, error)
}

// authService - implementasi Service
type authService struct {
	repo    Repository
	storage storage.Service
}

// NewService - factory function untuk membuat service
func NewService(repo Repository, storageSvc ...storage.Service) Service {
	var s storage.Service
	if len(storageSvc) > 0 {
		s = storageSvc[0]
	}
	return &authService{repo: repo, storage: s}
}

// validateGenderAndBirthDate memvalidasi gender ('male'/'female') dan birth_date ('YYYY-MM-DD', tidak di masa depan).
func validateGenderAndBirthDate(gender, birthDate *string) (*time.Time, error) {
	if gender != nil && *gender != "" && *gender != "male" && *gender != "female" {
		return nil, errors.New("gender tidak valid")
	}
	if birthDate == nil || *birthDate == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", *birthDate)
	if err != nil {
		return nil, errors.New("format tanggal lahir tidak valid")
	}
	if parsed.After(time.Now()) {
		return nil, errors.New("tanggal lahir tidak boleh di masa depan")
	}
	return &parsed, nil
}

// Register - daftarkan user baru
func (s *authService) Register(req RegisterRequest) (*AuthResponse, error) {
	// Cek apakah email sudah terdaftar
	existingUser, _ := s.repo.GetUserByEmail(req.Email)
	if existingUser != nil {
		return nil, errors.New("email sudah terdaftar")
	}

	birthDate, err := validateGenderAndBirthDate(req.Gender, req.BirthDate)
	if err != nil {
		return nil, err
	}

	// Hash password
	hashedPassword, err := utils.HashPassword(req.Password)
	if err != nil {
		return nil, errors.New("gagal hash password")
	}

	var gender *string
	if req.Gender != nil && *req.Gender != "" {
		g := *req.Gender
		gender = &g
	}

	// Buat user baru
	user := &User{
		ID:           uuid.New().String(),
		Email:        req.Email,
		PasswordHash: hashedPassword,
		Name:         req.Name,
		Gender:       gender,
		BirthDate:    birthDate,
		Role:         "respondent", // default role
		IsActive:     true,
	}

	if err := s.repo.CreateUser(user); err != nil {
		return nil, errors.New("gagal membuat user")
	}

	// Generate tokens
	accessToken, refreshToken, expiresIn, err := s.generateTokens(user)
	if err != nil {
		return nil, err
	}

	var birthDateStr *string
	if user.BirthDate != nil {
		formatted := user.BirthDate.Format("2006-01-02")
		birthDateStr = &formatted
	}

	return &AuthResponse{
		User: UserInfo{
			ID:        user.ID,
			Email:     user.Email,
			Name:      user.Name,
			Gender:    user.Gender,
			BirthDate: birthDateStr,
			Role:      user.Role,
			IsActive:  user.IsActive,
		},
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    expiresIn,
	}, nil
}

// Login - autentikasi user
func (s *authService) Login(req LoginRequest) (*AuthResponse, error) {
	// Cari user berdasarkan email
	user, err := s.repo.GetUserByEmail(req.Email)
	if err != nil {
		return nil, errors.New("email atau password salah")
	}

	// Cek password
	if err := utils.CheckPassword(req.Password, user.PasswordHash); err != nil {
		return nil, errors.New("email atau password salah")
	}

	// Cek apakah user aktif
	if !user.IsActive {
		return nil, errors.New("akun tidak aktif")
	}

	// Generate tokens
	accessToken, refreshToken, expiresIn, err := s.generateTokens(user)
	if err != nil {
		return nil, err
	}

	return &AuthResponse{
		User: UserInfo{
			ID:       user.ID,
			Email:    user.Email,
			Name:     user.Name,
			Role:     user.Role,
			IsActive: user.IsActive,
		},
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    expiresIn,
	}, nil
}

// RefreshToken - generate access token baru dari refresh token
func (s *authService) RefreshToken(tokenString string) (*AuthResponse, error) {
	// Hash token untuk cari di database (simpan hash, bukan plain)
	tokenHash := utils.HashSHA256(tokenString)

	// Cari refresh token di database
	refreshToken, err := s.repo.GetRefreshToken(tokenHash)
	if err != nil {
		return nil, errors.New("refresh token tidak valid")
	}

	// Cek apakah token sudah expired
	if time.Now().After(refreshToken.ExpiresAt) {
		// Hapus token yang sudah expired
		s.repo.DeleteRefreshToken(tokenHash)
		return nil, errors.New("refresh token sudah expired")
	}

	// Ambil data user
	user, err := s.repo.GetUserByID(refreshToken.UserID)
	if err != nil {
		return nil, errors.New("user tidak ditemukan")
	}

	// Generate tokens baru
	accessToken, newRefreshToken, expiresIn, err := s.generateTokens(user)
	if err != nil {
		return nil, err
	}

	// Hapus refresh token lama (one-time use)
	s.repo.DeleteRefreshToken(tokenHash)

	return &AuthResponse{
		User: UserInfo{
			ID:       user.ID,
			Email:    user.Email,
			Name:     user.Name,
			Role:     user.Role,
			IsActive: user.IsActive,
		},
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    expiresIn,
	}, nil
}

// GetProfile - ambil profil user
func (s *authService) GetProfile(userID string) (*ProfileResponse, error) {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return nil, errors.New("user tidak ditemukan")
	}

	return toProfileResponse(user), nil
}

// UpdateProfile - update data profil user (name, phone, gender, birth_date)
func (s *authService) UpdateProfile(userID string, req UpdateProfileRequest) (*ProfileResponse, error) {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return nil, errors.New("user tidak ditemukan")
	}

	birthDate, err := validateGenderAndBirthDate(req.Gender, req.BirthDate)
	if err != nil {
		return nil, err
	}

	// PATCH: field yang TIDAK dikirim harus dibiarkan apa adanya. Sebelumnya
	// setiap field ditimpa tanpa syarat, jadi mengirim {"name": "..."} saja
	// diam-diam menghapus phone, gender, dan tanggal lahir user.
	if strings.TrimSpace(req.Name) != "" {
		user.Name = req.Name
	}
	if req.Phone != nil {
		if strings.TrimSpace(*req.Phone) == "" {
			user.Phone = nil // string kosong = permintaan eksplisit untuk mengosongkan
		} else {
			user.Phone = req.Phone
		}
	}
	if req.Gender != nil {
		if *req.Gender == "" {
			user.Gender = nil
		} else {
			user.Gender = req.Gender
		}
	}
	if req.BirthDate != nil {
		// birthDate bernilai nil kalau klien mengirim string kosong — itu
		// artinya "hapus tanggal lahir", bukan "jangan diubah".
		user.BirthDate = birthDate
	}

	if err := s.repo.UpdateUser(user); err != nil {
		return nil, errors.New("gagal menyimpan profil")
	}

	return toProfileResponse(user), nil
}

// ChangePassword - ganti password user, memaksa re-login di device lain
func (s *authService) ChangePassword(userID string, req ChangePasswordRequest) error {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return errors.New("user tidak ditemukan")
	}

	if err := utils.CheckPassword(req.CurrentPassword, user.PasswordHash); err != nil {
		return errors.New("password saat ini salah")
	}

	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		return errors.New("gagal hash password")
	}
	user.PasswordHash = hashedPassword

	if err := s.repo.UpdateUser(user); err != nil {
		return errors.New("gagal menyimpan password baru")
	}

	// Paksa re-login di semua device lain
	_ = s.repo.DeleteUserRefreshTokens(userID)

	return nil
}

// UpdatePhoto - upload/ganti foto profil user
func (s *authService) UpdatePhoto(userID string, file *multipart.FileHeader) (*ProfileResponse, error) {
	user, err := s.repo.GetUserByID(userID)
	if err != nil {
		return nil, errors.New("user tidak ditemukan")
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		return nil, errors.New("format file tidak didukung (gunakan jpg, png, webp)")
	}
	if file.Size > 10*1024*1024 {
		return nil, errors.New("ukuran file terlalu besar (max 10MB)")
	}

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)

	src, err := file.Open()
	if err != nil {
		return nil, errors.New("gagal membaca file")
	}
	defer src.Close()

	var photoURL string
	if s.storage != nil {
		uploadedURL, err := s.storage.Upload(context.Background(), "uploads/profile", filename, src, file.Size, file.Header.Get("Content-Type"))
		if err != nil {
			return nil, fmt.Errorf("gagal menyimpan file ke storage: %w", err)
		}
		photoURL = uploadedURL
	} else {
		uploadDir := filepath.Join("uploads", "profile")
		if _, err := os.Stat(uploadDir); os.IsNotExist(err) {
			os.MkdirAll(uploadDir, 0755)
		}
		fullPath := filepath.Join(uploadDir, filename)
		dst, err := os.Create(fullPath)
		if err != nil {
			return nil, errors.New("gagal menyimpan file")
		}
		defer dst.Close()

		if _, err := dst.ReadFrom(src); err != nil {
			return nil, errors.New("gagal menyimpan file")
		}
		photoURL = fmt.Sprintf("/uploads/profile/%s", filename)
	}

	// Hapus foto lama kalau ada
	if user.PhotoURL != nil && *user.PhotoURL != "" {
		if s.storage != nil {
			_ = s.storage.Delete(context.Background(), *user.PhotoURL)
		} else {
			oldPath := filepath.Join(".", *user.PhotoURL)
			if _, statErr := os.Stat(oldPath); statErr == nil {
				os.Remove(oldPath)
			}
		}
	}

	user.PhotoURL = &photoURL

	if err := s.repo.UpdateUser(user); err != nil {
		return nil, errors.New("gagal menyimpan foto profil")
	}

	return toProfileResponse(user), nil
}

// toProfileResponse - konversi User model ke ProfileResponse DTO
func toProfileResponse(user *User) *ProfileResponse {
	resp := &ProfileResponse{
		ID:        user.ID,
		Email:     user.Email,
		Name:      user.Name,
		Phone:     user.Phone,
		Gender:    user.Gender,
		PhotoURL:  user.PhotoURL,
		Role:      user.Role,
		IsActive:  user.IsActive,
		CreatedAt: user.CreatedAt.Format("2006-01-02"),
	}
	if user.BirthDate != nil {
		formatted := user.BirthDate.Format("2006-01-02")
		resp.BirthDate = &formatted
	}
	return resp
}

// generateTokens - helper untuk generate access & refresh token
func (s *authService) generateTokens(user *User) (accessToken, refreshToken string, expiresIn int64, err error) {
	if user.Role != "admin" && user.Role != "respondent" {
		return "", "", 0, errors.New("role tidak valid")
	}

	// Generate access token
	accessToken, err = utils.GenerateJWT(user.ID, user.Email, user.Role)
	if err != nil {
		return "", "", 0, errors.New("gagal generate access token")
	}

	// Generate refresh token (random string)
	refreshToken = uuid.New().String()
	tokenHash := utils.HashSHA256(refreshToken)

	// Simpan refresh token ke database
	cfg := config.Load()

	rt := &RefreshToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(cfg.RefreshTokenExpiration),
	}

	if err := s.repo.CreateRefreshToken(rt); err != nil {
		return "", "", 0, errors.New("gagal simpan refresh token")
	}

	// expires_in HARUS mencerminkan umur JWT yang sebenarnya. Dulu dipaku 86400
	// sementara TTL token diambil dari JWT_EXPIRATION — kalau nilainya diubah
	// jadi 1 jam, frontend menyimpan cookie 24 jam berisi token yang sudah mati:
	// middleware meloloskan user, lalu semua request-nya 401.
	return accessToken, refreshToken, int64(cfg.JWTExpiration.Seconds()), nil
}
