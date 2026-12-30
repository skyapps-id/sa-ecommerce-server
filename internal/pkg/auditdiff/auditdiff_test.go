package auditdiff

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func doc(t *testing.T, s string) any {
	t.Helper()
	if s == "" {
		return nil
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestChanges(t *testing.T) {
	const id = `"01a2bbb5-d677-7e48-8bf2-93538c125a86"`
	cases := []struct{ name, before, after, sent, want string }{
		{"only what differs", `{"id":` + id + `,"name":"A","price":"100","updated_at":"1"}`, `{"id":` + id + `,"name":"A","price":"120","updated_at":"2"}`,
			`{"name":"A","price":"120"}`, "price: 100 -> 120"},
		{"list items by name", `{"variants":[{"sku":"S1","price":1},{"sku":"S2","price":2}]}`, `{"variants":[{"sku":"S2","price":3},{"sku":"S1","price":1}]}`,
			"", "variants.S2.price: 2 -> 3"},
		{"items added and removed", `{"variants":[{"sku":"S1","price":1}]}`, `{"variants":[{"sku":"S2","price":2}]}`,
			"", "variants.S1.price: 1 -> <nil>|variants.S1.sku: S1 -> <nil>|variants.S2.price: <nil> -> 2|variants.S2.sku: <nil> -> S2"},
		{"items without a name", `{"rows":[{"qty":1},{"qty":2}]}`, `{"rows":[{"qty":1},{"qty":5}]}`, "", "rows.2.qty: 2 -> 5"},
		{"a new document leaves out what is empty", "", `{"id":` + id + `,"name":"A","note":"","tags":[],"on":false}`, `{"name":"A"}`, "name: <nil> -> A"},
		{"a deleted document", `{"name":"A","note":""}`, "", "", "name: A -> <nil>"},
		{"an action keeps its reason", `{"status":"posted"}`, `{"status":"void"}`, `{"reason":"salah"}`, "status: posted -> void|reason: <nil> -> salah"},
		{"no document: what was sent", "", "", `{"month":"2026-11"}`, "month: <nil> -> 2026-11"},
		{"secrets", "", "", `{"password":"rahasia123","new_password":"x","current_password":"y"}`,
			"current_password: <nil> -> ***|new_password: <nil> -> ***|password: <nil> -> ***"},
		{"account numbers", `{"account_number":"1234567890"}`, `{"account_number":"1234500000"}`, "", "account_number: ***7890 -> ***0000"},
		{"switched off", `{"is_active":true}`, `{"is_active":false}`, "", "is_active: true -> false"},
		{"nothing is nothing", `{"a":null,"b":false}`, `{"a":"","b":null}`, "", ""},
		{"plain lists", `{"permissions":["a","b"]}`, `{"permissions":["a"]}`, "", "permissions: a, b -> a"},
		{"ids mean nothing", `{"role_id":` + id + `,"role":{"name":"X"}}`, `{"role_id":"01a2bbb5-d677-7e48-8bf2-93538c125a87","role":{"name":"Y"}}`, "", "role.name: X -> Y"},
	}
	for _, c := range cases {
		var got []string
		for _, x := range Changes(doc(t, c.before), doc(t, c.after), doc(t, c.sent)) {
			got = append(got, fmt.Sprintf("%s: %v -> %v", x.Field, x.Old, x.New))
		}
		if s := strings.Join(got, "|"); s != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, s, c.want)
		}
	}
}

func TestChangesAreBounded(t *testing.T) {
	m := map[string]any{"text": strings.Repeat("é", 1000)}
	for i := range 500 {
		m[fmt.Sprintf("a%03d", i)] = "x"
	}
	out := Changes(nil, m, nil)
	if len(out) != maxChanges {
		t.Errorf("%d changes", len(out))
	}
	if v := clean("text", m["text"]).(string); len([]rune(v)) != maxText+1 {
		t.Errorf("%d characters", len([]rune(v)))
	}
}
