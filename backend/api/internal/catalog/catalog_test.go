package catalog

import "testing"

func TestParseNear(t *testing.T) {
	if n, err := ParseNear(""); n != nil || err != nil {
		t.Fatal("empty should be no location")
	}
	if n, err := ParseNear(" 17.7142 , 83.3237"); err != nil || n.Lat != 17.7142 || n.Lng != 83.3237 {
		t.Fatalf("got %v %v", n, err)
	}
	for _, bad := range []string{"17.7", "91,0", "0,181", "a,b", "17.7;83.3"} {
		if _, err := ParseNear(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	p := page(20, 20, 21)
	if !p.HasMore || p.NextCursor == nil {
		t.Fatal("expected another page")
	}
	n, err := decodeCursor(*p.NextCursor)
	if err != nil || n != 40 {
		t.Fatalf("got %d %v", n, err)
	}
	if page(0, 20, 20).HasMore {
		t.Fatal("exact page should be the last")
	}
	if _, err := decodeCursor("!!"); err == nil {
		t.Fatal("bad cursor accepted")
	}
}
