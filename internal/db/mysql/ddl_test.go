package mysql

import "testing"

func TestStripDefiner(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{
			"CREATE ALGORITHM=UNDEFINED DEFINER=`root`@`%` SQL SECURITY DEFINER VIEW `v` AS select 1",
			"CREATE ALGORITHM=UNDEFINED SQL SECURITY DEFINER VIEW `v` AS select 1",
		},
		{"CREATE DEFINER=`a``b`@`h``x` VIEW `v` AS select 1", "CREATE VIEW `v` AS select 1"},
		{"CREATE VIEW `v` AS select 1", "CREATE VIEW `v` AS select 1"},
	}
	for _, tc := range tests {
		if got := stripDefiner(tc.in); got != tc.want {
			t.Errorf("stripDefiner(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
