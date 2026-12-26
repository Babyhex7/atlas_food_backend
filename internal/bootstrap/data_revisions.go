package bootstrap

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"atlas_food/internal/domain/food"

	"gorm.io/gorm"
)

// dataRevision - perubahan data (bukan skema) yang wajib dijalankan tepat sekali per database.
// Dicatat di tabel data_revisions supaya revisi tidak menimpa ulang perubahan yang
// dibuat admin setelahnya (mis. admin mengganti nama kategori lewat dashboard).
type dataRevision struct {
	ID  string
	Run func(tx *gorm.DB) error
}

type dataRevisionLog struct {
	ID        string    `gorm:"type:varchar(100);primaryKey"`
	AppliedAt time.Time `gorm:"not null"`
}

func (dataRevisionLog) TableName() string { return "data_revisions" }

// atlasCategory - nama & urutan kategori resmi sesuai buku Atlas Makananku cetak.
type atlasCategory struct {
	Code  string
	Name  string
	Order int
}

// atlasCategories - kode kategori sudah benar sejak awal, tetapi nama lamanya salah
// terjemah (mis. AMK = "Aneka Minuman Keras", KK = "Kue Kering"). AH (alat makan)
// diletakkan paling akhir karena ditampilkan sebagai seksi terpisah.
var atlasCategories = []atlasCategory{
	{"MP", "Makanan Pokok", 1},
	{"LH", "Lauk Hewani", 2},
	{"LN", "Lauk Nabati", 3},
	{"AS", "Sayur", 4},
	{"AB", "Buah", 5},
	{"AP", "Roti, Kue, dan Jajanan Pasar", 6},
	{"AMK", "Makanan dan Minuman Kemasan Pabrikan", 7},
	{"KK", "Keripik dan Kerupuk", 8},
	{"ABK", "Bumbu dan Kondimen", 9},
	{"AK", "Makanan Siap Saji", 10},
	{"MDL", "Minyak dan Lemak", 11},
	{"GK", "Gula dan Konfeksioneri", 12},
	{"AH", "Alat Makan/Alat Ukur Rumah Tangga", 13},
}

// beverageCodes - item yang dikonsumsi sebagai minuman (dipakai filter "Tambah Minuman").
// Kental manis (GK-01) sengaja tidak masuk: ia bahan tambahan, bukan minuman.
var beverageCodes = []string{
	"AMK-07", "AMK-08", "AMK-09", "AMK-10", "AMK-11", "AMK-12",
	"GK-02", "GK-04", "GK-05", "GK-06",
}

// legacyCategoryTarget - kategori contoh lama (sample data) dipindah ke kategori atlas
// yang maknanya sama, lalu kategori lamanya dihapus agar tidak muncul dobel di UI.
var legacyCategoryTarget = map[string]string{
	"staples": "MP",
	"protein": "LH",
	"fruits":  "AB",
	"drinks":  "AMK",
}

var dataRevisions = []dataRevision{
	{ID: "2026-12-review-01-categories", Run: reviseAtlasCategories},
	{ID: "2026-12-review-02-beverages", Run: reviseBeverageFlags},
	{ID: "2026-12-review-03-air-putih", Run: reviseAddAirPutih},
	{ID: "2026-12-review-04-pempek-cuko", Run: reviseSplitPempekCuko},
	{ID: "2026-12-review-05-pempek-cuko-images", Run: revisePempekCukoImages},
}

// syncBundledAtlasAssets menyalin aset foto revisi yang disimpan di data/assets/atlas
// ke ./uploads/atlas jika belum ada di disk, agar foto hasil potong (mis. Cuko ABK-16
// dan Pempek AP-32) selalu tersedia saat server dijalankan di environment baru.
func syncBundledAtlasAssets() {
	srcRoot := filepath.Join("data", "assets", "atlas")
	dstRoot := filepath.Join("uploads", "atlas")
	if _, err := os.Stat(srcRoot); err != nil {
		return
	}
	_ = filepath.Walk(srcRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return nil
		}
		dst := filepath.Join(dstRoot, rel)
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer in.Close()
		out, err := os.Create(dst)
		if err != nil {
			return nil
		}
		defer out.Close()
		_, _ = io.Copy(out, in)
		return nil
	})
}

// ApplyDataRevisions menjalankan revisi data yang belum pernah diterapkan, masing-masing
// dalam transaksi sendiri. Gagal satu = berhenti (fail-closed) agar tidak setengah jadi.
func ApplyDataRevisions(db *gorm.DB) error {
	syncBundledAtlasAssets()
	if err := db.AutoMigrate(&dataRevisionLog{}); err != nil {
		return fmt.Errorf("migrasi tabel data_revisions: %w", err)
	}
	for _, rev := range dataRevisions {
		var cnt int64
		if err := db.Model(&dataRevisionLog{}).Where("id = ?", rev.ID).Count(&cnt).Error; err != nil {
			return err
		}
		if cnt > 0 {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := rev.Run(tx); err != nil {
				return err
			}
			return tx.Create(&dataRevisionLog{ID: rev.ID, AppliedAt: time.Now()}).Error
		})
		if err != nil {
			return fmt.Errorf("revisi data %s: %w", rev.ID, err)
		}
		log.Printf("✅ Revisi data diterapkan: %s", rev.ID)
	}
	return nil
}

func reviseAtlasCategories(tx *gorm.DB) error {
	for _, c := range atlasCategories {
		if err := tx.Model(&food.Category{}).Where("code = ?", c.Code).
			Updates(map[string]interface{}{"name": c.Name, "display_order": c.Order}).Error; err != nil {
			return err
		}
	}
	for legacyCode, targetCode := range legacyCategoryTarget {
		var legacy, target food.Category
		if err := tx.Where("code = ?", legacyCode).First(&legacy).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		if err := tx.Where("code = ?", targetCode).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// Kategori atlas belum ada (DB contoh): biarkan kategori lama tetap hidup.
				continue
			}
			return err
		}
		// Item dari kategori lama 'drinks' tetap minuman setelah dipindah.
		if legacyCode == "drinks" {
			if err := tx.Model(&food.Food{}).Where("category_id = ?", legacy.ID).
				Update("is_beverage", true).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&food.Food{}).Where("category_id = ?", legacy.ID).
			Update("category_id", target.ID).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", legacy.ID).Delete(&food.Category{}).Error; err != nil {
			return err
		}
	}
	return nil
}

func reviseBeverageFlags(tx *gorm.DB) error {
	return tx.Model(&food.Food{}).Where("code IN ?", beverageCodes).Update("is_beverage", true).Error
}

// reviseAddAirPutih menambahkan "Air Putih" (diminta reviewer) sebagai minuman.
// Foto porsinya memakai ulang foto gelas atlas (AH-03 & AH-04) karena volume air
// diperkirakan dari ukuran gelas; berat dalam mL (air: 1 mL ≈ 1 g).
// Gizi sengaja tidak diisi: air putih tidak mengandung energi/makronutrien.
func reviseAddAirPutih(tx *gorm.DB) error {
	var exists int64
	if err := tx.Model(&food.Food{}).Where("code = ? OR name = ?", "AMK-15", "Air Putih").Count(&exists).Error; err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	var amk food.Category
	if err := tx.Where("code = ?", "AMK").First(&amk).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil // DB contoh tanpa kategori atlas: lewati.
		}
		return err
	}
	air := food.Food{
		Code:        "AMK-15",
		Name:        "Air Putih",
		LocalName:   "Plain Water",
		Description: "Air minum (air putih/air mineral). Perkirakan volume dari ukuran gelas.",
		PhotoType:   "series",
		CategoryID:  &amk.ID,
		IsActive:    true,
		IsBeverage:  true,
	}
	if err := tx.Create(&air).Error; err != nil {
		return err
	}
	// Ambil ulang ID yang dibuat default UUID() di sisi database.
	if err := tx.Where("code = ?", air.Code).First(&air).Error; err != nil {
		return err
	}

	var glassImages []food.AsServedImage
	if err := tx.Table("as_served_images i").Select("i.*").
		Joins("JOIN as_served_sets s ON s.id = i.set_id").
		Where("s.code IN ?", []string{"SET-AH-04", "SET-AH-03"}).
		Order("i.weight_gram ASC").Find(&glassImages).Error; err != nil {
		return err
	}
	if len(glassImages) == 0 {
		return nil // Tanpa foto gelas, Air Putih tetap bisa diisi lewat input mL manual.
	}

	set := food.AsServedSet{
		Code:        "SET-AMK-15",
		Name:        "Air Putih Portion Set",
		Description: "Volume air putih berdasarkan ukuran gelas atlas",
		FoodID:      &air.ID,
		Category:    "AMK",
	}
	if err := tx.Create(&set).Error; err != nil {
		return err
	}
	if err := tx.Where("code = ?", set.Code).First(&set).Error; err != nil {
		return err
	}
	for i, g := range glassImages {
		label := string(rune('A' + i))
		img := food.AsServedImage{
			SetID:        set.ID,
			Label:        label,
			ImageURL:     g.ImageURL,
			ThumbnailURL: g.ThumbnailURL,
			WeightGram:   g.WeightGram,
			Description:  fmt.Sprintf("Porsi %s - %.0fmL (gelas penuh)", label, g.WeightGram),
			DisplayOrder: i + 1,
		}
		if err := tx.Create(&img).Error; err != nil {
			return err
		}
	}
	return nil
}

// reviseSplitPempekCuko memisahkan cuko dari pempek. Di foto atlas AP-32, label A–E
// adalah pempek dan F–I adalah mangkuk cuko; sebelumnya semua tercampur sebagai
// "porsi pempek". Cuko dipindah menjadi item tersendiri di kategori Bumbu dan Kondimen
// (ABK) dengan label F–I dipertahankan agar sesuai huruf yang tercetak di foto.
// Nilai gizi cuko tidak diisi karena TKPI tidak memuat "cuko pempek"; diisi pakar via admin.
func reviseSplitPempekCuko(tx *gorm.DB) error {
	var pempekSet food.AsServedSet
	if err := tx.Where("code = ?", "SET-AP-32").First(&pempekSet).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	var abk food.Category
	if err := tx.Where("code = ?", "ABK").First(&abk).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	cukoLabels := []string{"F", "G", "H", "I"}
	var cukoImages []food.AsServedImage
	if err := tx.Where("set_id = ? AND label IN ?", pempekSet.ID, cukoLabels).
		Order("display_order ASC").Find(&cukoImages).Error; err != nil {
		return err
	}
	if len(cukoImages) == 0 {
		return nil // Sudah dipisah (atau data berbeda): tidak ada yang perlu dipindah.
	}

	var cuko food.Food
	err := tx.Where("code = ?", "ABK-16").First(&cuko).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cuko = food.Food{
			Code:        "ABK-16",
			Name:        "Cuko Pempek",
			LocalName:   "Pempek Vinegar Sauce",
			Description: "Kuah cuko pendamping pempek, diukur per mangkuk kecil.",
			PhotoType:   "series",
			CategoryID:  &abk.ID,
			IsActive:    true,
		}
		if err := tx.Create(&cuko).Error; err != nil {
			return err
		}
		if err := tx.Where("code = ?", cuko.Code).First(&cuko).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	cukoSet := food.AsServedSet{
		Code:        "SET-ABK-16",
		Name:        "Cuko Pempek Portion Set",
		Description: "Porsi cuko pempek (label F–I pada foto pempek atlas)",
		FoodID:      &cuko.ID,
		Category:    "ABK",
	}
	if err := tx.Where("code = ?", cukoSet.Code).FirstOrCreate(&cukoSet).Error; err != nil {
		return err
	}
	// ID dibuat oleh default UUID() di database sehingga struct tidak menerimanya
	// saat insert; ambil ulang supaya gambar tidak dipindah ke set_id kosong.
	if err := tx.Where("code = ?", cukoSet.Code).First(&cukoSet).Error; err != nil {
		return err
	}
	if cukoSet.ID == "" {
		return errors.New("set porsi cuko gagal dibuat")
	}
	for i, img := range cukoImages {
		if err := tx.Model(&food.AsServedImage{}).Where("id = ?", img.ID).Updates(map[string]interface{}{
			"set_id":        cukoSet.ID,
			"display_order": i + 1,
			"description":   fmt.Sprintf("Porsi %s - %.0fg cuko", img.Label, img.WeightGram),
		}).Error; err != nil {
			return err
		}
	}

	// Pempek otomatis menyarankan cuko sebagai bahan tambahan di Step 4.
	var pempek food.Food
	if err := tx.Where("code = ?", "AP-32").First(&pempek).Error; err == nil {
		var linked int64
		if err := tx.Model(&food.AssociatedFood{}).
			Where("food_id = ? AND associated_food_id = ?", pempek.ID, cuko.ID).Count(&linked).Error; err != nil {
			return err
		}
		if linked == 0 {
			if err := tx.Create(&food.AssociatedFood{
				FoodID: pempek.ID, AssociatedFoodID: cuko.ID, Priority: 1, IsDefault: true,
			}).Error; err != nil {
				return err
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

// revisePempekCukoImages memastikan foto Cuko Pempek (ABK-16) menggunakan gambar hasil
// potong per porsi (F: 25g, G: 40g, H: 50g, I: 100g) di kategori Bumbu dan Kondimen (ABK),
// serta foto Pempek (AP-32) hanya menampilkan porsi pempek (A–E) tanpa gambar cuko.
func revisePempekCukoImages(tx *gorm.DB) error {
	var abk food.Category
	if err := tx.Where("code = ?", "ABK").First(&abk).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}

	// 1. Pastikan item Cuko Pempek (ABK-16) ada dan berada di kategori ABK dengan tipe series.
	var cuko food.Food
	if err := tx.Where("code = ?", "ABK-16").First(&cuko).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		cuko = food.Food{
			Code:        "ABK-16",
			Name:        "Cuko Pempek",
			LocalName:   "Pempek Vinegar Sauce",
			Description: "Kuah cuko pendamping pempek, diukur per cup kecil.",
			PhotoType:   "series",
			CategoryID:  &abk.ID,
			IsActive:    true,
		}
		if err := tx.Create(&cuko).Error; err != nil {
			return err
		}
		if err := tx.Where("code = ?", cuko.Code).First(&cuko).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		if err := tx.Model(&food.Food{}).Where("id = ?", cuko.ID).Updates(map[string]interface{}{
			"category_id": abk.ID,
			"photo_type":  "series",
			"is_active":   true,
		}).Error; err != nil {
			return err
		}
	}

	// 2. Pastikan SET-ABK-16 dan 4 foto potongan cuko (F, G, H, I) terpasang dengan URL baru.
	cukoSet := food.AsServedSet{
		Code:        "SET-ABK-16",
		Name:        "Cuko Pempek Portion Set",
		Description: "Porsi cuko pempek hasil potong (F–I) pada kelompok Bumbu dan Kondimen",
		FoodID:      &cuko.ID,
		Category:    "ABK",
	}
	if err := tx.Where("code = ?", cukoSet.Code).FirstOrCreate(&cukoSet).Error; err != nil {
		return err
	}
	if err := tx.Where("code = ?", cukoSet.Code).First(&cukoSet).Error; err != nil {
		return err
	}

	cukoPortions := []struct {
		Label  string
		Weight float64
		Order  int
	}{
		{"F", 25, 1},
		{"G", 40, 2},
		{"H", 50, 3},
		{"I", 100, 4},
	}
	for _, p := range cukoPortions {
		imgURL := fmt.Sprintf("/uploads/atlas/ABK/ABK-16_%s.jpg", p.Label)
		desc := fmt.Sprintf("Porsi %s - %.0fg cuko", p.Label, p.Weight)
		var existing food.AsServedImage
		err := tx.Where("set_id = ? AND label = ?", cukoSet.ID, p.Label).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if err := tx.Create(&food.AsServedImage{
				SetID:        cukoSet.ID,
				Label:        p.Label,
				ImageURL:     imgURL,
				ThumbnailURL: imgURL,
				WeightGram:   p.Weight,
				Description:  desc,
				DisplayOrder: p.Order,
			}).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if err := tx.Model(&food.AsServedImage{}).Where("id = ?", existing.ID).Updates(map[string]interface{}{
				"image_url":     imgURL,
				"thumbnail_url": imgURL,
				"weight_gram":   p.Weight,
				"description":   desc,
				"display_order": p.Order,
			}).Error; err != nil {
				return err
			}
		}
	}

	// 3. Perbarui Pempek (AP-32) agar hanya memuat porsi pempek (A–E) dengan foto pempek saja.
	var pempek food.Food
	if err := tx.Where("code = ?", "AP-32").First(&pempek).Error; err == nil {
		if err := tx.Model(&food.Food{}).Where("id = ?", pempek.ID).Updates(map[string]interface{}{
			"photo_type": "series",
		}).Error; err != nil {
			return err
		}

		var pempekSet food.AsServedSet
		if err := tx.Where("code = ?", "SET-AP-32").First(&pempekSet).Error; err == nil {
			// Bersihkan label cuko jika masih tersisa di set pempek.
			if err := tx.Where("set_id = ? AND label IN ?", pempekSet.ID, []string{"F", "G", "H", "I"}).
				Delete(&food.AsServedImage{}).Error; err != nil {
				return err
			}
			for _, label := range []string{"A", "B", "C", "D", "E"} {
				imgURL := fmt.Sprintf("/uploads/atlas/AP/AP-32_%s.jpg", label)
				if err := tx.Model(&food.AsServedImage{}).
					Where("set_id = ? AND label = ?", pempekSet.ID, label).
					Updates(map[string]interface{}{
						"image_url":     imgURL,
						"thumbnail_url": imgURL,
					}).Error; err != nil {
					return err
				}
			}
		}

		// Pastikan Pempek tetap menyarankan Cuko Pempek sebagai bahan tambahan.
		var linked int64
		if err := tx.Model(&food.AssociatedFood{}).
			Where("food_id = ? AND associated_food_id = ?", pempek.ID, cuko.ID).Count(&linked).Error; err != nil {
			return err
		}
		if linked == 0 {
			if err := tx.Create(&food.AssociatedFood{
				FoodID: pempek.ID, AssociatedFoodID: cuko.ID, Priority: 1, IsDefault: true,
			}).Error; err != nil {
				return err
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	return nil
}
