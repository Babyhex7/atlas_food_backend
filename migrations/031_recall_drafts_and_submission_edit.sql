-- Migration: Draft recall + edit hasil recall dari riwayat
-- Created at: 2026-12-09
-- Purpose:
--   1. recall_drafts  : responden bisa "Simpan Draft" lalu melanjutkan recall nanti
--                       (satu draft per user per survey, isi = state wizard frontend).
--   2. edited_at      : penanda kapan responden terakhir memperbaiki hasil recall.
-- Catatan: AutoMigrate di cmd/api/main.go membuat struktur yang sama saat startup.

CREATE TABLE IF NOT EXISTS recall_drafts (
    id CHAR(36) PRIMARY KEY,
    user_id CHAR(36) NOT NULL,
    survey_id CHAR(36) NOT NULL,
    data LONGTEXT NOT NULL,
    created_at DATETIME(3) NULL,
    updated_at DATETIME(3) NULL,
    UNIQUE KEY uniq_draft_user_survey (user_id, survey_id),
    INDEX idx_recall_drafts_survey_id (survey_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE survey_submissions
  ADD COLUMN edited_at DATETIME(3) NULL COMMENT 'Terakhir diedit responden dari halaman riwayat';
