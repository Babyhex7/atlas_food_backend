package food

import "testing"

// Jenis food/drink kini berasal dari flag is_beverage karena kategori atlas tidak
// punya kategori "minuman"; kategori lama 'drinks' tetap dianggap minuman.
func TestResolveFoodType(t *testing.T) {
	cases := []struct {
		name string
		food *Food
		want string
	}{
		{"nil aman", nil, "food"},
		{"flag minuman", &Food{IsBeverage: true, Category: &Category{Code: "AMK"}}, "drink"},
		{"kategori lama drinks", &Food{Category: &Category{Code: "drinks"}}, "drink"},
		{"makanan biasa", &Food{Category: &Category{Code: "MP"}}, "food"},
		{"tanpa kategori", &Food{}, "food"},
	}
	for _, c := range cases {
		if got := resolveFoodType(c.food); got != c.want {
			t.Errorf("%s: resolveFoodType = %q, want %q", c.name, got, c.want)
		}
	}
}
