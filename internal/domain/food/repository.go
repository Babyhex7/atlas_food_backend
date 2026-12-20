package food

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository interface {
	// Food operations
	CreateFood(food *Food) error
	GetFoodByID(id string) (*Food, error)
	GetFoodByCode(code string) (*Food, error)
	ListFoods(categoryID string, page, limit int) ([]Food, int64, error)
	ListFoodsFiltered(f ListFoodsFilter) ([]Food, int64, error)
	ListActiveFoods(categoryID string, page, limit int) ([]Food, int64, error)
	UpdateFood(food *Food) error
	DeleteFood(id string) error
	SearchFoods(query string, categoryID string, foodType string, limit int) ([]Food, error)

	// Associated Food operations
	GetAssociatedFoods(foodID string) ([]AssociatedFood, error)
	SetAssociatedFoods(foodID string, items []AssociatedFoodInput) ([]AssociatedFood, error)

	// Public Food operations (Find Your Food)
	SearchFoodsPublic(query string, foodType string, scope string, limit int) ([]Food, error)
	GetFeaturedFoodSuggestions() ([]string, error)
	GetFoodWithPortionPhotos(foodID string) (*Food, []AsServedImage, error)
	GetFoodsByCategory(categoryCode string, limit int) ([]Food, error)
	GetFoodNutrients(foodID string) ([]FoodNutrient, error)
	GetAllCategories() ([]Category, error)
	GetPrimaryImagesForFoods(foodIDs []string) (map[string]string, error)

	// Nutrient operations
	GetNutrientsByFoodID(foodID string) ([]FoodNutrient, error)
	UpsertFoodNutrients(nutrients []FoodNutrient) error
	GetNutrientTypeByID(id int) (*NutrientType, error)
	ListNutrientTypes() ([]NutrientType, error)
	ListNutrientUnits() ([]NutrientUnit, error)

	// Category operations
	ListCategories() ([]Category, error)
	GetCategoryByID(id string) (*Category, error)
	GetCategoryByCode(code string) (*Category, error)
	CreateCategory(category *Category) error
	UpdateCategory(category *Category) error
	DeleteCategory(id string) error
	CountFoodsByCategoryID(id string) (int64, error)

	// Portion Method operations
	GetPortionMethodsByFoodID(foodID string) ([]PortionSizeMethod, error)
	CreatePortionMethod(method *PortionSizeMethod) error
	UpdatePortionMethod(method *PortionSizeMethod) error
	DeletePortionMethod(id int) error

	// As Served operations
	ListAsServedSets() ([]AsServedSet, error)
	CreateAsServedSet(set *AsServedSet) error
	GetAsServedSetByCode(code string) (*AsServedSet, error)
	GetAsServedSetsByFoodID(foodID string) ([]AsServedSet, error)
	GetAsServedImagesBySetID(setID string) ([]AsServedImage, error)
	CreateAsServedImages(images []AsServedImage) error
	GetAsServedSetByID(id string) (*AsServedSet, error)
	UpdateAsServedSet(set *AsServedSet) error
	DeleteAsServedSet(id string) error
	GetAsServedImageByID(id string) (*AsServedImage, error)
	GetAsServedImageByDescription(setID, description string) (*AsServedImage, error)
	UpdateAsServedImage(image *AsServedImage) error
	DeleteAsServedImage(id string) error

	// Portion method lookup (untuk update/delete per-id)
	GetPortionMethodByID(id int) (*PortionSizeMethod, error)
}

// foodRepository - implementasi Repository di atas GORM
type foodRepository struct {
	db *gorm.DB
}

// NewRepository - buat instance repository food dengan koneksi database
func NewRepository(db *gorm.DB) Repository {
	return &foodRepository{db: db}
}

// CreateFood - simpan food baru ke tabel foods
func (r *foodRepository) CreateFood(food *Food) error {
	return r.db.Create(food).Error
}

// GetFoodByID - ambil satu food berdasarkan ID beserta kategorinya
func (r *foodRepository) GetFoodByID(id string) (*Food, error) {
	var food Food
	err := r.db.Preload("Category").Where("id = ?", id).First(&food).Error
	if err != nil {
		return nil, err
	}
	return &food, nil
}

// GetFoodByCode - ambil satu food berdasarkan kode unik (mis. MP-01)
func (r *foodRepository) GetFoodByCode(code string) (*Food, error) {
	var food Food
	err := r.db.Where("code = ?", code).First(&food).Error
	return &food, err
}

// ListFoods - daftar food per halaman (admin: termasuk yang non-aktif)
func (r *foodRepository) ListFoods(categoryID string, page, limit int) ([]Food, int64, error) {
	return r.ListFoodsFiltered(ListFoodsFilter{CategoryID: categoryID, Page: page, Limit: limit})
}

// ListActiveFoods - daftar food per halaman, hanya yang is_active = true (dipakai endpoint publik)
func (r *foodRepository) ListActiveFoods(categoryID string, page, limit int) ([]Food, int64, error) {
	return r.ListFoodsFiltered(ListFoodsFilter{CategoryID: categoryID, Page: page, Limit: limit, ActiveOnly: true})
}

// ListFoodsFilter - filter daftar admin
type ListFoodsFilter struct {
	CategoryID string
	Search     string
	PhotoType  string
	IsActive   *bool
	ActiveOnly bool
	Page       int
	Limit      int
}

// ListFoodsFiltered - query daftar food dengan filter kategori/status/tipe foto/pencarian + pagination.
// Mengembalikan data halaman ini dan total seluruh baris yang cocok
func (r *foodRepository) ListFoodsFiltered(f ListFoodsFilter) ([]Food, int64, error) {
	var foods []Food
	var total int64
	query := r.db.Model(&Food{}).Preload("Category")

	if f.CategoryID != "" {
		query = query.Where("category_id = ?", f.CategoryID)
	}
	if f.ActiveOnly {
		query = query.Where("is_active = ?", true)
	} else if f.IsActive != nil {
		query = query.Where("is_active = ?", *f.IsActive)
	}
	if f.PhotoType == "series" || f.PhotoType == "range" {
		query = query.Where("photo_type = ?", f.PhotoType)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := escapeLikePattern(s)
		query = query.Where(
			"(foods.name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
			like, like, like,
		)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := f.Page
	limit := f.Limit
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit
	err := query.Order("foods.name ASC").Offset(offset).Limit(limit).Find(&foods).Error
	return foods, total, err
}

// listFoods - pembungkus internal ListFoodsFiltered untuk pemakaian lama
func (r *foodRepository) listFoods(categoryID string, page, limit int, activeOnly bool) ([]Food, int64, error) {
	return r.ListFoodsFiltered(ListFoodsFilter{
		CategoryID: categoryID,
		Page:       page,
		Limit:      limit,
		ActiveOnly: activeOnly,
	})
}

// UpdateFood - simpan perubahan data food
func (r *foodRepository) UpdateFood(food *Food) error {
	return r.db.Save(food).Error
}

// DeleteFood - hapus food berdasarkan ID
func (r *foodRepository) DeleteFood(id string) error {
	return r.db.Where("id = ?", id).Delete(&Food{}).Error
}

// applyFoodTypeFilter membatasi hasil ke makanan atau minuman.
// Minuman = flag foods.is_beverage (atau kategori lama 'drinks'). Makanan = sisanya,
// tanpa alat makan (AH) karena alat ukur rumah tangga bukan item yang dikonsumsi.
// Query wajib sudah LEFT JOIN categories c.
func applyFoodTypeFilter(q *gorm.DB, foodType string) *gorm.DB {
	switch strings.ToLower(strings.TrimSpace(foodType)) {
	case "drink":
		return q.Where("(foods.is_beverage = ? OR c.code = ?)", true, "drinks")
	case "food":
		return q.Where("foods.is_beverage = ?", false).
			Where("(c.code IS NULL OR c.code NOT IN ('drinks', 'AH'))")
	}
	return q
}

// SearchFoods - cari makanan aktif dengan FULLTEXT (MATCH ... AGAINST) plus fallback LIKE pada nama/nama lokal/kode.
// Bisa dipersempit per kategori atau per tipe (food/drink)
func (r *foodRepository) SearchFoods(query string, categoryID string, foodType string, limit int) ([]Food, error) {
	var foods []Food

	// Join kategori untuk filter type
	q := r.db.Preload("Category").
		Joins("LEFT JOIN categories c ON c.id = foods.category_id").
		Where("foods.is_active = ?", true)

	// Filter berdasarkan categoryID jika disediakan (lebih spesifik)
	if categoryID != "" {
		q = q.Where("foods.category_id = ?", categoryID)
	} else {
		// Aturan food/drink sama persis dengan pencarian publik (flag is_beverage).
		q = applyFoodTypeFilter(q, foodType)
	}

	trimmed := strings.TrimSpace(query)
	if trimmed != "" {
		normalized := strings.TrimSpace(normalizeSearchQuery(trimmed))
		likeQuery := escapeLikePattern(trimmed)
		matchQuery := sanitizeFulltextQuery(trimmed)

		if normalized != "" && !strings.EqualFold(normalized, trimmed) {
			normLikeQuery := escapeLikePattern(normalized)
			normMatchQuery := sanitizeFulltextQuery(normalized)

			q = q.Where(
				"(MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR foods.name LIKE ? OR foods.name LIKE ? OR foods.local_name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				matchQuery, normMatchQuery, likeQuery, normLikeQuery, likeQuery, normLikeQuery, likeQuery,
			)
		} else if matchQuery != "" {
			q = q.Where(
				"(MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR foods.name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				matchQuery, likeQuery, likeQuery, likeQuery,
			)
		} else {
			// Kata kunci seluruhnya operator (mis. "+++") — sisakan LIKE saja.
			q = q.Where(
				"(foods.name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				likeQuery, likeQuery, likeQuery,
			)
		}
	}

	q = orderBySearchRelevance(q, query)
	err := q.Limit(limit).Find(&foods).Error
	return foods, err
}

// GetNutrientsByFoodID - ambil semua nilai gizi per 100g milik sebuah food beserta tipe & satuannya
func (r *foodRepository) GetNutrientsByFoodID(foodID string) ([]FoodNutrient, error) {
	var nutrients []FoodNutrient
	err := r.db.Preload("NutrientType.Unit").Where("food_id = ?", foodID).Find(&nutrients).Error
	return nutrients, err
}

// UpsertFoodNutrients - simpan/perbarui banyak nilai gizi sekaligus dalam satu transaksi
func (r *foodRepository) UpsertFoodNutrients(nutrients []FoodNutrient) error {
	if len(nutrients) == 0 {
		return nil
	}
	foodID := nutrients[0].FoodID
	return r.db.Transaction(func(tx *gorm.DB) error {
		typeIDs := make([]int, len(nutrients))
		for i, n := range nutrients {
			typeIDs[i] = n.NutrientTypeID
		}
		if err := tx.Where("food_id = ? AND nutrient_type_id IN ?", foodID, typeIDs).Delete(&FoodNutrient{}).Error; err != nil {
			return err
		}
		return tx.Create(&nutrients).Error
	})
}

// GetNutrientTypeByID - ambil tipe nutrisi (mis. energi, protein) beserta satuannya
func (r *foodRepository) GetNutrientTypeByID(id int) (*NutrientType, error) {
	var nt NutrientType
	err := r.db.Preload("Unit").Where("id = ?", id).First(&nt).Error
	return &nt, err
}

// ListNutrientTypes - ambil semua tipe nutrisi beserta satuannya, urut berdasarkan display_order
func (r *foodRepository) ListNutrientTypes() ([]NutrientType, error) {
	var types []NutrientType
	err := r.db.Preload("Unit").Order("display_order ASC, id ASC").Find(&types).Error
	return types, err
}

// ListNutrientUnits - ambil seluruh unit satuan nutrisi
func (r *foodRepository) ListNutrientUnits() ([]NutrientUnit, error) {
	var units []NutrientUnit
	err := r.db.Order("id ASC").Find(&units).Error
	return units, err
}

// ListCategories - ambil semua kategori, urut sesuai display_order
func (r *foodRepository) ListCategories() ([]Category, error) {
	var categories []Category
	err := r.db.Order("display_order ASC").Find(&categories).Error
	return categories, err
}

// GetCategoryByID - ambil satu kategori berdasarkan ID
func (r *foodRepository) GetCategoryByID(id string) (*Category, error) {
	var category Category
	err := r.db.Where("id = ?", id).First(&category).Error
	return &category, err
}

// GetCategoryByCode - ambil satu kategori berdasarkan kode (mis. "drinks")
func (r *foodRepository) GetCategoryByCode(code string) (*Category, error) {
	var category Category
	err := r.db.Where("code = ?", code).First(&category).Error
	return &category, err
}

// GetPortionMethodsByFoodID - ambil semua metode porsi milik sebuah food, urut display_order
func (r *foodRepository) GetPortionMethodsByFoodID(foodID string) ([]PortionSizeMethod, error) {
	var methods []PortionSizeMethod
	err := r.db.Where("food_id = ?", foodID).Order("display_order ASC").Find(&methods).Error
	return methods, err
}

// CreatePortionMethod - simpan metode porsi baru untuk sebuah food
func (r *foodRepository) CreatePortionMethod(method *PortionSizeMethod) error {
	return r.db.Create(method).Error
}

// UpdatePortionMethod - simpan perubahan metode porsi
func (r *foodRepository) UpdatePortionMethod(method *PortionSizeMethod) error {
	return r.db.Save(method).Error
}

// DeletePortionMethod - hapus metode porsi berdasarkan ID
func (r *foodRepository) DeletePortionMethod(id int) error {
	return r.db.Where("id = ?", id).Delete(&PortionSizeMethod{}).Error
}

// ListAsServedSets - ambil semua set foto as-served
func (r *foodRepository) ListAsServedSets() ([]AsServedSet, error) {
	var sets []AsServedSet
	err := r.db.Find(&sets).Error
	return sets, err
}

// CreateAsServedSet - simpan set foto as-served baru
func (r *foodRepository) CreateAsServedSet(set *AsServedSet) error {
	return r.db.Create(set).Error
}

// GetAsServedSetByCode - ambil set as-served berdasarkan kode uniknya
func (r *foodRepository) GetAsServedSetByCode(code string) (*AsServedSet, error) {
	var set AsServedSet
	err := r.db.Where("code = ?", code).First(&set).Error
	return &set, err
}

// GetAsServedSetsByFoodID - ambil semua set as-served milik sebuah food, urut waktu dibuat
func (r *foodRepository) GetAsServedSetsByFoodID(foodID string) ([]AsServedSet, error) {
	var sets []AsServedSet
	err := r.db.Where("food_id = ?", foodID).Order("created_at ASC").Find(&sets).Error
	return sets, err
}

// GetAsServedImageByDescription - cari satu foto porsi di dalam set berdasarkan kolom description
// (dipakai untuk mendeteksi foto yang sudah ada saat sinkronisasi)
func (r *foodRepository) GetAsServedImageByDescription(setID, description string) (*AsServedImage, error) {
	var image AsServedImage
	err := r.db.Where("set_id = ? AND description = ?", setID, description).First(&image).Error
	return &image, err
}

// GetAsServedImagesBySetID - ambil semua foto porsi dalam satu set, urut display_order
func (r *foodRepository) GetAsServedImagesBySetID(setID string) ([]AsServedImage, error) {
	var images []AsServedImage
	err := r.db.Where("set_id = ?", setID).Order("display_order ASC").Find(&images).Error
	return images, err
}

// CreateAsServedImages - simpan banyak foto porsi sekaligus (bulk insert)
func (r *foodRepository) CreateAsServedImages(images []AsServedImage) error {
	return r.db.Create(&images).Error
}

// GetFoodWithPortionPhotos - Get food detail with portion photos (Public)
// Optimized: No N+1 query, uses JOIN and Preload
func (r *foodRepository) GetFoodWithPortionPhotos(foodID string) (*Food, []AsServedImage, error) {
	// Use channels for concurrent operations
	type result struct {
		food          *Food
		portionPhotos []AsServedImage
		err           error
	}
	
	resultChan := make(chan result, 2)
	
	// Goroutine 1: Fetch food with category (preloaded)
	go func() {
		var f Food
		err := r.db.Preload("Category").
			Where("id = ? AND is_active = ?", foodID, true).
			First(&f).Error
		resultChan <- result{food: &f, err: err}
	}()
	
	// Goroutine 2: Fetch portion photos with JOIN (avoid N+1)
	go func() {
		var photos []AsServedImage
		err := r.db.Table("as_served_images asi").
			Select("asi.*").
			Joins("JOIN as_served_sets ass ON ass.id = asi.set_id").
			Where("ass.food_id = ?", foodID).
			Order("asi.display_order ASC").
			Find(&photos).Error
		resultChan <- result{portionPhotos: photos, err: err}
	}()
	
	// Collect results from both goroutines
	var foodResult, photosResult result
	for i := 0; i < 2; i++ {
		res := <-resultChan
		if res.food != nil {
			foodResult = res
		} else {
			photosResult = res
		}
	}
	
	// Check for errors
	if foodResult.err != nil {
		return nil, nil, foodResult.err
	}
	if photosResult.err != nil {
		return foodResult.food, []AsServedImage{}, nil // Return empty photos if error
	}
	
	return foodResult.food, photosResult.portionPhotos, nil
}

// SearchFoodsPublic - Search foods with FULLTEXT (Public, no auth required)
// Optimized: Single query with Preload, no N+1
//
// foodType: "food" | "drink" | "" (kosong = semua). Filter mengikuti aturan yang
// sama dengan SearchFoods (authenticated): drink = flag is_beverage (lihat applyFoodTypeFilter).
//
// scope: "additional" | "" (jika "additional", mengecualikan makanan pokok, siap saji berat, alat ukur)
func (r *foodRepository) SearchFoodsPublic(query string, foodType string, scope string, limit int) ([]Food, error) {
	var foods []Food

	// LEFT JOIN kategori supaya filter food_type bisa memakai categories.code.
	// Select dibuat eksplisit: tanpa itu query menjadi "SELECT *" atas hasil join,
	// dan kolom bernama sama di kedua tabel (id, code, name, created_at) bisa
	// saling menimpa saat di-scan ke struct Food.
	q := r.db.Preload("Category"). // Preload to avoid N+1
					Select("foods.*").
					Joins("LEFT JOIN categories c ON c.id = foods.category_id").
					Where("foods.is_active = ?", true)

	q = applyFoodTypeFilter(q, foodType)

	// Filter scope=additional: mengecualikan makanan pokok & menu utama berat (MP, AK, AMK),
	// alat makan (AH), dan minuman (kecuali dipilih eksplisit lewat foodType).
	if strings.EqualFold(strings.TrimSpace(scope), "additional") {
		q = q.Where("(c.code IS NULL OR c.code NOT IN ('MP', 'AK', 'AMK', 'AH', 'drinks'))")
	}

	trimmed := strings.TrimSpace(query)
	if trimmed != "" {
		normalized := strings.TrimSpace(normalizeSearchQuery(trimmed))
		likeQuery := escapeLikePattern(trimmed)
		matchQuery := sanitizeFulltextQuery(trimmed)

		if normalized != "" && !strings.EqualFold(normalized, trimmed) {
			normLikeQuery := escapeLikePattern(normalized)
			normMatchQuery := sanitizeFulltextQuery(normalized)

			q = q.Where(
				"(MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR foods.name LIKE ? OR foods.name LIKE ? OR foods.local_name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				matchQuery, normMatchQuery, likeQuery, normLikeQuery, likeQuery, normLikeQuery, likeQuery,
			)
		} else if matchQuery != "" {
			q = q.Where(
				"(MATCH(foods.name, foods.local_name) AGAINST(? IN BOOLEAN MODE) OR foods.name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				matchQuery, likeQuery, likeQuery, likeQuery,
			)
		} else {
			q = q.Where(
				"(foods.name LIKE ? OR foods.local_name LIKE ? OR foods.code LIKE ?)",
				likeQuery, likeQuery, likeQuery,
			)
		}
	}

	q = orderBySearchRelevance(q, query)
	err := q.Limit(limit).Find(&foods).Error
	return foods, err
}

// GetFeaturedFoodSuggestions - ambil daftar nama makanan aktif dari database sebagai rekomendasi pencarian
func (r *foodRepository) GetFeaturedFoodSuggestions() ([]string, error) {
	var names []string
	// Ambil perwakilan makanan aktif dari kategori utama
	err := r.db.Table("foods f").
		Joins("JOIN categories c ON c.id = f.category_id").
		Where("f.is_active = ?", true).
		Where("c.code IN ('MP', 'LH', 'LN', 'AS', 'AB', 'AP', 'AMK')").
		Where("f.code NOT LIKE 'AH%' AND f.code NOT LIKE 'drinks%'").
		Order("c.display_order ASC, f.name ASC").
		Limit(8).
		Pluck("f.name", &names).Error

	if err != nil || len(names) == 0 {
		err = r.db.Table("foods").
			Where("is_active = ?", true).
			Order("name ASC").
			Limit(8).
			Pluck("name", &names).Error
	}
	return names, err
}

// GetFoodsByCategory - Get all foods in a category (Public)
// Optimized: Single JOIN query, no N+1
func (r *foodRepository) GetFoodsByCategory(categoryCode string, limit int) ([]Food, error) {
	var foods []Food
	
	err := r.db.Preload("Category").
		Joins("JOIN categories ON categories.id = foods.category_id").
		Where("categories.code = ? AND foods.is_active = ?", categoryCode, true).
		Limit(limit).
		Find(&foods).Error
	
	return foods, err
}

// GetAllCategories - Get all categories (Public)
func (r *foodRepository) GetAllCategories() ([]Category, error) {
	var categories []Category
	err := r.db.Order("display_order ASC").Find(&categories).Error
	return categories, err
}

// GetFoodNutrients - Get nutrients for a food
// Optimized: Uses Preload to avoid N+1
func (r *foodRepository) GetFoodNutrients(foodID string) ([]FoodNutrient, error) {
	var nutrients []FoodNutrient
	err := r.db.
		Preload("NutrientType.Unit"). // Nested preload
		Where("food_id = ?", foodID).
		Find(&nutrients).Error
	return nutrients, err
}

// GetAssociatedFoods - ambil daftar associated foods untuk sebuah makanan
func (r *foodRepository) GetAssociatedFoods(foodID string) ([]AssociatedFood, error) {
	var list []AssociatedFood
	err := r.db.
		Preload("AssociatedFood.Category").
		Where("food_id = ?", foodID).
		Order("priority ASC, id ASC").
		Find(&list).Error
	return list, err
}

// SetAssociatedFoods - ganti seluruh daftar associated foods untuk sebuah makanan secara atomik
func (r *foodRepository) SetAssociatedFoods(foodID string, items []AssociatedFoodInput) ([]AssociatedFood, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Hapus relasi lama
		if err := tx.Where("food_id = ?", foodID).Delete(&AssociatedFood{}).Error; err != nil {
			return err
		}

		if len(items) == 0 {
			return nil
		}

		records := make([]AssociatedFood, 0, len(items))
		for i, item := range items {
			priority := item.Priority
			if priority == 0 {
				priority = i + 1
			}
			records = append(records, AssociatedFood{
				FoodID:           foodID,
				AssociatedFoodID: item.AssociatedFoodID,
				Priority:         priority,
				IsDefault:        item.IsDefault,
				CreatedAt:        time.Now(),
			})
		}

		return tx.Create(&records).Error
	})

	if err != nil {
		return nil, err
	}

	return r.GetAssociatedFoods(foodID)
}

// GetPrimaryImagesForFoods - Ambil URL foto representatif (thumbnail / image_url) untuk daftar foodID.
// Mengutamakan foto dengan porsi maksimal/penuh (display_order DESC, label DESC) agar thumbnail menampilkan makanan dengan piring penuh.
func (r *foodRepository) GetPrimaryImagesForFoods(foodIDs []string) (map[string]string, error) {
	if len(foodIDs) == 0 {
		return map[string]string{}, nil
	}

	type Row struct {
		FoodID       string `gorm:"column:food_id"`
		ImageURL     string `gorm:"column:image_url"`
		ThumbnailURL string `gorm:"column:thumbnail_url"`
	}

	var rows []Row
	// Ambil dari as_served_images via as_served_sets
	// Urutkan display_order DESC dan label DESC agar memilih foto porsi penuh (Porsi H/terbesar)
	err := r.db.Table("as_served_sets ass").
		Select("ass.food_id, asi.image_url, asi.thumbnail_url").
		Joins("JOIN as_served_images asi ON asi.set_id = ass.id").
		Where("ass.food_id IN (?)", foodIDs).
		Order("asi.weight_gram DESC, asi.display_order DESC, asi.label DESC").
		Scan(&rows).Error

	result := make(map[string]string, len(foodIDs))
	if err == nil {
		for _, row := range rows {
			if _, exists := result[row.FoodID]; !exists {
				url := row.ImageURL
				if url == "" {
					url = row.ThumbnailURL
				}
				if url != "" {
					result[row.FoodID] = url
				}
			}
		}
	}

	// Fallback untuk makanan yang fotonya di food_images
	var missing []string
	for _, id := range foodIDs {
		if _, ok := result[id]; !ok {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 {
		var fiRows []struct {
			PrimaryFoodID string `gorm:"column:primary_food_id"`
			ImageURL      string `gorm:"column:image_url"`
			ThumbnailURL  string `gorm:"column:thumbnail_url"`
		}
		_ = r.db.Table("food_images").
			Select("primary_food_id, image_url, thumbnail_url").
			Where("primary_food_id IN (?) AND status = 'published'", missing).
			Order("created_at DESC").
			Scan(&fiRows)
		for _, fi := range fiRows {
			if _, exists := result[fi.PrimaryFoodID]; !exists {
				url := fi.ImageURL
				if url == "" {
					url = fi.ThumbnailURL
				}
				if url != "" {
					result[fi.PrimaryFoodID] = url
				}
			}
		}
	}

	return result, nil
}

// orderBySearchRelevance - pasang ORDER BY relevansi (lihat searchRelevanceOrder)
// sebelum LIMIT, supaya baris paling cocok tidak terpotong.
func orderBySearchRelevance(q *gorm.DB, query string) *gorm.DB {
	// Peringkat memakai ejaan baku ("telor" -> "telur") supaya baris yang
	// cocok lewat kamus sinonim tetap bisa menempati peringkat "sama persis".
	sql, args := searchRelevanceOrder(normalizeSearchQuery(strings.TrimSpace(query)))
	if sql == "" {
		return q.Order("foods.name ASC")
	}
	return q.Order(clause.OrderBy{Expression: clause.Expr{SQL: sql, Vars: args, WithoutParentheses: true}})
}
