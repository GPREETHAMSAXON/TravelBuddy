package notification

import "testing"

func TestRupees(t *testing.T) {
	for in, want := range map[int64]string{0: "₹0", 5: "₹0.05", 85000: "₹850", 127550: "₹1,275.50",
		12345600: "₹1,23,456", 1234567800: "₹1,23,45,678"} {
		if got := rupees(in); got != want {
			t.Errorf("rupees(%d) = %q, want %q", in, got, want)
		}
	}
}
