-- Migration: Penyesuaian hasil review "Atlas Digital" (Desember 2026)
-- Created at: 2026-12-20
-- Purpose:
--   1. foods.is_beverage        : penanda minuman untuk kotak "Tambah Minuman" di recall.
--   2. password_reset_tokens    : token sekali pakai (hash SHA-256) untuk fitur lupa kata sandi.
--   3. data_revisions           : catatan revisi data yang sudah dijalankan.
-- Catatan: AutoMigrate + bootstrap.ApplyDataRevisions di cmd/api/main.go menjalankan
-- struktur DAN perubahan data ini otomatis saat startup (sekali per database):
--   - nama & urutan 13 kategori disesuaikan dengan buku Atlas Makananku cetak,
--   - kategori contoh lama (staples/protein/fruits/drinks) digabung ke kategori atlas,
--   - flag minuman untuk AMK-07..12 dan GK-02, GK-04..06,
--   - item baru AMK-15 "Air Putih" (foto porsi dari gelas AH-03/AH-04),
--   - cuko (label F–I foto AP-32) dipisah menjadi ABK-16 "Cuko Pempek".
-- File ini hanya untuk dokumentasi/eksekusi manual struktur tabelnya.

ALTER TABLE foods
  ADD COLUMN is_beverage TINYINT(1) NOT NULL DEFAULT 0 COMMENT 'Item dikonsumsi sebagai minuman';
CREATE INDEX idx_foods_is_beverage ON foods(is_beverage);

CREATE TABLE IF NOT EXISTS password_reset_tokens (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    user_id CHAR(36) NOT NULL,
    token_hash CHAR(64) NOT NULL,
    expires_at DATETIME(3) NOT NULL,
    used_at DATETIME(3) NULL,
    created_at DATETIME(3) NULL,
    UNIQUE KEY idx_password_reset_tokens_token_hash (token_hash),
    INDEX idx_password_reset_tokens_user_id (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS data_revisions (
    id VARCHAR(100) PRIMARY KEY,
    applied_at DATETIME(3) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

UPDATE categories SET name = 'Makanan Pokok', display_order = 1 WHERE code = 'MP';
UPDATE categories SET name = 'Lauk Hewani', display_order = 2 WHERE code = 'LH';
UPDATE categories SET name = 'Lauk Nabati', display_order = 3 WHERE code = 'LN';
UPDATE categories SET name = 'Sayur', display_order = 4 WHERE code = 'AS';
UPDATE categories SET name = 'Buah', display_order = 5 WHERE code = 'AB';
UPDATE categories SET name = 'Roti, Kue, dan Jajanan Pasar', display_order = 6 WHERE code = 'AP';
UPDATE categories SET name = 'Makanan dan Minuman Kemasan Pabrikan', display_order = 7 WHERE code = 'AMK';
UPDATE categories SET name = 'Keripik dan Kerupuk', display_order = 8 WHERE code = 'KK';
UPDATE categories SET name = 'Bumbu dan Kondimen', display_order = 9 WHERE code = 'ABK';
UPDATE categories SET name = 'Makanan Siap Saji', display_order = 10 WHERE code = 'AK';
UPDATE categories SET name = 'Minyak dan Lemak', display_order = 11 WHERE code = 'MDL';
UPDATE categories SET name = 'Gula dan Konfeksioneri', display_order = 12 WHERE code = 'GK';
UPDATE categories SET name = 'Alat Makan/Alat Ukur Rumah Tangga', display_order = 13 WHERE code = 'AH';

UPDATE foods SET is_beverage = 1
 WHERE code IN ('AMK-07','AMK-08','AMK-09','AMK-10','AMK-11','AMK-12','GK-02','GK-04','GK-05','GK-06');
