package router

import (
	"atlas_food/internal/infra/mailer"
	"time"

	"atlas_food/internal/config"
	"atlas_food/internal/domain/ai"
	"atlas_food/internal/domain/annotation"
	"atlas_food/internal/domain/auth"
	"atlas_food/internal/domain/collab"
	"atlas_food/internal/domain/food"
	"atlas_food/internal/domain/submission"
	"atlas_food/internal/domain/survey"
	"atlas_food/internal/domain/upload"
	"atlas_food/internal/infra/storage"
	"atlas_food/internal/pkg/gemini"
	"atlas_food/internal/pkg/groq"
	"atlas_food/internal/pkg/middleware"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/penglongli/gin-metrics/ginmetrics"
	"gorm.io/gorm"
)

// Setup - mengkonfigurasi dan mengembalikan Gin router dengan semua route
// db: koneksi database GORM untuk diinject ke handler
// cfg: konfigurasi aplikasi (dipakai antara lain untuk generate link survey)
// hub: WebSocket hub untuk real-time collaboration
func Setup(db *gorm.DB, cfg *config.Config, hub *collab.Hub) *gin.Engine {
	// Set mode Gin dari konfigurasi. Dulu ini dipaku ke DebugMode sehingga
	// produksi ikut menyemburkan stack trace dan log route ke stdout.
	if cfg != nil && cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	// Origin yang diizinkan dipakai bersama oleh CORS dan handshake WebSocket.
	var allowedOrigins []string
	if cfg != nil {
		allowedOrigins = cfg.AllowedOrigins()
	}

	// Buat router baru
	r := gin.New()

	// Global middleware
	r.Use(gin.Recovery())            // Recovery dari panic
	r.Use(middleware.Logger())       // Log setiap request
	r.Use(middleware.CORS(allowedOrigins)) // CORS handling (allowlist, bukan wildcard)
	r.Use(middleware.ErrorHandler()) // Global error handling

	// Setup Prometheus metrics monitoring middleware (/metrics endpoint)
	m := ginmetrics.GetMonitor()
	m.SetMetricPath("/metrics")
	m.SetSlowTime(10)
	m.SetDuration([]float64{0.1, 0.3, 1.2, 5, 10})
	m.Use(r)

	// Health check endpoint (tanpa auth)
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "service": "atlas-food-api"})
	})

	// API v1 group
	v1 := r.Group("/api/v1")
	{
		// ======== PUBLIC ROUTES (NO AUTH) ========
		
		// Public Food Routes (Find Your Food feature)
		foodRepo := food.NewRepository(db)
		publicFoodHandler := food.NewPublicHandler(foodRepo)

		// Annotation domain — CMS polygon (admin) + konsumsi published (public)
		annotationRepo := annotation.NewRepository(db)
		annotationService := annotation.NewService(annotationRepo)
		publicAnnotationHandler := annotation.NewPublicHandler(annotationService)

		publicGroup := v1.Group("/public")
		publicGroup.Use(middleware.RateLimiter(120, time.Minute)) // 120 req/min per IP
		{
			// Food search & browse
			publicGroup.GET("/foods/search", publicFoodHandler.SearchFoods)
			publicGroup.GET("/foods/suggestions", publicFoodHandler.GetFoodSuggestions)
			publicGroup.GET("/foods/:id", publicFoodHandler.GetFoodDetail)
			publicGroup.GET("/foods/:id/associated", publicFoodHandler.GetAssociatedFoods)

			// Categories
			publicGroup.GET("/categories", publicFoodHandler.GetCategories)
			publicGroup.GET("/categories/:code/foods", publicFoodHandler.GetFoodsByCategory)

			// Anotasi published (draft tidak pernah terekspos di sini)
			publicAnnotationHandler.SetupRoutes(publicGroup)
		}
		
		// ======== AUTHENTICATED ROUTES ========
		
		// Storage & Upload domain
		storageSvc, err := storage.NewService(storage.Config{
			Driver:      cfg.StorageDriver,
			UploadPath:  cfg.UploadPath,
			Bucket:      cfg.StorageBucket,
			Endpoint:    cfg.StorageEndpoint,
			AccessKeyID: cfg.StorageAccessKeyID,
			SecretKey:   cfg.StorageSecretKey,
			PublicURL:   cfg.StoragePublicURL,
			UseSSL:      cfg.StorageUseSSL,
		})
		if err != nil {
			log.Printf("Peringatan: Gagal inisialisasi storage driver %s (%v), fallback ke local storage", cfg.StorageDriver, err)
			storageSvc = storage.NewLocalStorage(cfg.UploadPath)
		}
		log.Printf("Storage service aktif: driver=%s bucket=%s", storageSvc.Driver(), cfg.StorageBucket)

		// Auth routes
		authHandler := auth.NewHandler(db, storageSvc)
		authGroup := v1.Group("/auth")
		authGroup.Use(middleware.RateLimiter(30, time.Minute)) // 30 req/min per IP for Auth
		{
			authGroup.POST("/register", authHandler.Register)
			authGroup.POST("/login", authHandler.Login)
			authGroup.POST("/refresh", authHandler.RefreshToken)

			// Lupa password: rate limit lebih ketat (5/menit/IP) karena tiap request bisa memicu email.
			resetHandler := auth.NewPasswordResetHandler(db, mailer.New(mailer.Config{
				Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser,
				Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
				// Link reset hanya boleh tercetak di log saat mode non-produksi.
				DevLogBody: !cfg.IsProduction(),
			}), cfg.FrontendURL)
			resetLimiter := middleware.RateLimiter(5, time.Minute)
			authGroup.POST("/forgot-password", resetLimiter, resetHandler.ForgotPassword)
			authGroup.POST("/reset-password", resetLimiter, resetHandler.ResetPassword)
			authGroup.GET("/me", middleware.JWTAuth(), authHandler.GetProfile)
			authGroup.PATCH("/me", middleware.JWTAuth(), authHandler.UpdateProfile)
			authGroup.PUT("/me/password", middleware.JWTAuth(), authHandler.ChangePassword)
			authGroup.POST("/me/photo", middleware.JWTAuth(), authHandler.UpdatePhoto)
		}

		// Survey domain
		surveyRepo := survey.NewRepository(db)
		surveyService := survey.NewService(surveyRepo, cfg.FrontendURL)
		surveyHandler := survey.NewHandler(surveyService)
		surveyHandler.SetupRoutes(v1, middleware.JWTAuth())

		// Food domain (authenticated) — butuh annotationService untuk foto terpadu
		foodService := food.NewService(foodRepo, annotationService)
		foodHandler := food.NewHandler(foodService)
		foodHandler.SetupRoutes(v1, middleware.JWTAuth())

		// Submission domain
		subRepo := submission.NewRepository(db)
		subService := submission.NewService(subRepo, surveyRepo, foodRepo)
		subHandler := submission.NewHandler(subService)
		subHandler.SetupRoutes(v1, middleware.JWTAuth())

		// AI domain
		aiRepo := ai.NewRepository(db)
		groqClient := groq.NewClient(cfg.GroqAPIKey, cfg.GroqModel, cfg.GroqBaseURL, cfg.GroqTimeoutSecs, cfg.GroqMaxTokens)
		geminiClient := gemini.NewClient(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.ImagenModel)
		aiService := ai.NewService(aiRepo, groqClient)
		aiGeneratorSvc := ai.NewGeneratorService(db, geminiClient)
		aiHandler := ai.NewHandler(aiService, aiGeneratorSvc)
		aiHandler.SetupRoutes(v1, middleware.JWTAuth())

		// Annotation domain (admin CMS)
		annotationHandler := annotation.NewHandler(annotationService)
		annotationHandler.SetupRoutes(v1, middleware.JWTAuth())

		uploadHandler := upload.NewHandler(cfg.UploadPath, storageSvc)
		uploadHandler.SetupRoutes(v1, middleware.JWTAuth())
		
		// ======== WEBSOCKET COLLABORATION ROUTES ========
		collabHandler := collab.NewHandler(hub, allowedOrigins)
		collabGroup := v1.Group("/collab")
		collabGroup.Use(middleware.JWTAuth()) // WebSocket requires authentication
		{
			collabGroup.GET("/rooms/:room_id/ws", collabHandler.HandleWebSocket)
			collabGroup.GET("/rooms/:room_id", collabHandler.GetRoomInfo)
			collabGroup.POST("/rooms/:room_id/invite", collabHandler.InviteToRoom)
			collabGroup.DELETE("/invites/:token", collabHandler.RevokeInvite)
			collabGroup.GET("/stats", collabHandler.GetHubStats)
		}
	}

	// Serve static files (uploads)
	r.Static("/uploads", "./uploads")

	return r
}
