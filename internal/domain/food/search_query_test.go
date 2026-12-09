package food

import (
	"strings"
	"testing"
)

// TestSanitizeFulltextQuery - operator BOOLEAN MODE harus dibuang.
//
// Regresi: input seperti `ayam "goreng` dulu diteruskan apa adanya ke
// AGAINST(... IN BOOLEAN MODE), MySQL menolaknya dengan error sintaks, dan
// endpoint pencarian makanan balas 500.
func TestSanitizeFulltextQuery(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"nasi", "nasi*"},
		{"nasi goreng", "nasi* goreng*"},
		{`ayam "goreng`, "ayam* goreng*"},
		{"nasi +", "nasi*"},
		{"+++", ""},
		{`@ > < ( ) ~`, ""},
		{"  ayam   bakar  ", "ayam* bakar*"},
	}

	for _, c := range cases {
		if got := sanitizeFulltextQuery(c.in); got != c.want {
			t.Errorf("sanitizeFulltextQuery(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}

// TestEscapeLikePattern - wildcard LIKE dari user harus jadi teks biasa,
// bukan pola yang mencocokkan semua baris.
func TestEscapeLikePattern(t *testing.T) {
	if got := escapeLikePattern("%"); got != `%\%%` {
		t.Errorf("escapeLikePattern(%%) = %q", got)
	}
	if got := escapeLikePattern("na_si"); got != `%na\_si%` {
		t.Errorf("escapeLikePattern(na_si) = %q", got)
	}
	if got := escapeLikePattern("nasi"); got != "%nasi%" {
		t.Errorf("escapeLikePattern(nasi) = %q", got)
	}
}

// TestNormalizeSearchQuery - typo akhiran dan ejaan umum harus dinormalisasi
func TestNormalizeSearchQuery(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"buncic", "buncis"},
		{"sayur buncic", "sayur buncis"},
		{"telor", "telur"},
		{"telor dadar", "telur dadar"},
		{"sambel", "sambal"},
		{"sambel terasi", "sambal terasi"},
		{"duren", "durian"},
		{"nasi putih", "nasi putih"},
	}

	for _, c := range cases {
		if got := normalizeSearchQuery(c.in); got != c.want {
			t.Errorf("normalizeSearchQuery(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}

// TestSearchRelevanceOrder - kata kunci lengkap harus menghasilkan peringkat
// "sama persis" lebih dulu, dan placeholder harus sebanyak argumennya.
func TestSearchRelevanceOrder(t *testing.T) {
	sql, args := searchRelevanceOrder("  Nasi   Goreng ")
	if sql == "" {
		t.Fatal("ORDER BY kosong untuk kata kunci valid")
	}
	if got := strings.Count(sql, "?"); got != len(args) {
		t.Fatalf("jumlah placeholder %d != jumlah argumen %d", got, len(args))
	}
	if args[0] != "nasi goreng" {
		t.Errorf("argumen exact match = %v, mau %q", args[0], "nasi goreng")
	}
	if args[2] != "nasi goreng%" {
		t.Errorf("argumen prefix = %v", args[2])
	}

	if sql, args := searchRelevanceOrder("   "); sql != "" || args != nil {
		t.Errorf("kata kunci kosong harus menghasilkan ORDER BY kosong")
	}

	// Wildcard LIKE dari user tidak boleh bocor menjadi pola.
	_, args = searchRelevanceOrder("50%")
	if args[2] != `50\%%` {
		t.Errorf("wildcard tidak di-escape: %v", args[2])
	}
}
