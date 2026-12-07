package conn

import "testing"

func TestMaskURLQueryPassword(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"postgres://u@h/db?password=s3&sslmode=require": "postgres://u@h/db?password=***&sslmode=require",
		"postgres://u:p@h/db?Password=s3":               "postgres://u:***@h/db?Password=***",
		"postgres://u@h/db?sslmode=require":             "postgres://u@h/db?sslmode=require",
	}
	for in, want := range cases {
		if got := MaskURL(in); got != want {
			t.Errorf("MaskURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTargetQueryPassword(t *testing.T) {
	t.Parallel()
	tg, err := ParseTarget("postgres://u@h/db?password=s3&application_name=x")
	if err != nil {
		t.Fatal(err)
	}
	if tg.Password != "s3" {
		t.Errorf("Password = %q, want s3", tg.Password)
	}
	if _, ok := tg.Conn.Params["password"]; ok {
		t.Errorf("password kept in Params: %v", tg.Conn.Params)
	}
	if tg.Conn.Params["application_name"] != "x" {
		t.Errorf("other params lost: %v", tg.Conn.Params)
	}
	tg, err = ParseTarget("postgres://u:fromuser@h/db?password=s3")
	if err != nil {
		t.Fatal(err)
	}
	if tg.Password != "fromuser" {
		t.Errorf("userinfo password must win, got %q", tg.Password)
	}
}
