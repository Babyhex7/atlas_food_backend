package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"atlas_food/internal/bootstrap"
	"atlas_food/internal/config"

	"github.com/joho/godotenv"
)

// main - CLI seeding data Find Your Food dari file Atlas_Makananku_FINAL.json ke database.
// Path JSON bisa diatur lewat env ATLAS_JSON_PATH
func main() {
	cleanFlag := flag.Bool("clean", false, "Bersihkan tabel foods & portion lama sebelum seeding")
	flag.Parse()

	// Load .env file
	if err := godotenv.Load(); err != nil {
		log.Println("⚠️  No .env file found, using environment variables")
	}

	// Initialize config
	cfg := config.Load()

	// Initialize database
	db := config.InitDB(cfg)

	if *cleanFlag {
		fmt.Println("🧹 Membersihkan data makanan & porsi lama di database...")
		if err := bootstrap.CleanFoodData(db); err != nil {
			log.Fatalf("❌ Gagal membersihkan data lama: %v", err)
		}
		fmt.Println("✅ Data makanan lama berhasil dibersihkan.")
	}

	fmt.Println("🌱 Starting Find Your Food data seeding...")
	fmt.Println("============================================================")

	// Get JSON file path
	jsonFilePath := os.Getenv("ATLAS_JSON_PATH")
	if jsonFilePath == "" {
		// Default to dataset path inside data/tkpi
		jsonFilePath = filepath.Join("data", "tkpi", "Atlas_Makananku_FINAL.json")
	}

	// Check if file exists
	if _, err := os.Stat(jsonFilePath); os.IsNotExist(err) {
		log.Fatalf("❌ JSON file not found: %s", jsonFilePath)
	}

	fmt.Printf("📄 Reading data from: %s\n", jsonFilePath)

	// Seed data
	if err := bootstrap.SeedFindYourFoodData(db, jsonFilePath); err != nil {
		log.Fatalf("❌ Failed to seed data: %v", err)
	}

	fmt.Println("============================================================")
	fmt.Println("✅ Seeding completed successfully!")
	fmt.Println("")
	fmt.Println("📊 Summary:")

	// Get counts
	var foodCount, categoryCount, photoCount int64
	db.Table("foods").Count(&foodCount)
	db.Table("categories").Count(&categoryCount)
	db.Table("as_served_images").Count(&photoCount)

	fmt.Printf("   - Categories: %d\n", categoryCount)
	fmt.Printf("   - Foods: %d\n", foodCount)
	fmt.Printf("   - Portion Photos: %d\n", photoCount)

	// Isi nilai gizi dari TKPI untuk makanan yang sudah dipetakan.
	// Dilewati (bukan gagal) bila file TKPI belum ada.
	tkpiOpts := bootstrap.DefaultTKPISeedOptions()
	if _, err := os.Stat(tkpiOpts.TKPIPath); err == nil {
		fmt.Println("")
		fmt.Println("🧪 Seeding gizi TKPI...")
		res, err := bootstrap.SeedTKPINutrients(db, tkpiOpts)
		if err != nil {
			log.Fatalf("❌ Failed to seed TKPI nutrients: %v", err)
		}
		bootstrap.PrintTKPISeedResult(res)
	} else {
		fmt.Printf("ℹ️  File TKPI tidak ditemukan (%s), gizi tidak diisi\n", tkpiOpts.TKPIPath)
	}

	fmt.Println("")
	fmt.Println("🚀 You can now start the API server:")
	fmt.Println("   go run cmd/api/main.go")
}
