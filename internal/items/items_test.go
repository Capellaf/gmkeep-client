package items

import "testing"

func TestLookup(t *testing.T) {
	cases := []struct {
		index   int
		id      string
		enchant int
		ok      bool
	}{
		{7470, "T6_MAIN_ARCANESTAFF_UNDEAD", 3, true},
		{6463, "T6_2H_LONGBOW_UNDEAD", 2, true},
		{772, "T7_MEAL_PIE", 0, true},
		{0, "", 0, false},
		{-1, "", 0, false},
		{1 << 20, "", 0, false},
	}
	for _, c := range cases {
		id, enchant, ok := Lookup(c.index)
		if id != c.id || enchant != c.enchant || ok != c.ok {
			t.Errorf("Lookup(%d) = %q, %d, %v", c.index, id, enchant, ok)
		}
	}
}
