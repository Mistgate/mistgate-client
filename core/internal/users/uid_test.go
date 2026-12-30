package users

import "testing"

func TestParseUIDTakesOnlyAPersonsAccount(t *testing.T) {
	for value, want := range map[string]uint32{"500": 500, "501": 501, "2147483647": 2147483647} {
		if uid, ok := ParseUID(value); !ok || uid != want {
			t.Errorf("ParseUID(%q) = (%d, %v), want %d", value, uid, ok, want)
		}
	}
	for _, value := range []string{"", "0", "65", "499", "2147483648", "4294967294", "4294967797", "-2", "+501", "0501", " 501", "501 ", "me"} {
		if uid, ok := ParseUID(value); ok {
			t.Errorf("ParseUID(%q) = %d, want it refused", value, uid)
		}
	}
}
