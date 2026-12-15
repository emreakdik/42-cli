package i18n

import "testing"

func TestAllSupportedLanguagesContainAllEnglishKeys(t *testing.T) {
	enTable, ok := messages["en"]
	if !ok {
		t.Fatal("missing 'en' message table")
	}

	for _, lang := range Supported() {
		table, ok := messages[lang.Code]
		if !ok {
			t.Fatalf("missing message table for language %q", lang.Code)
		}
		for key := range enTable {
			if val, exists := table[key]; !exists || val == "" {
				t.Errorf("language %q is missing translation for key %q", lang.Code, key)
			}
		}
	}
}

func TestSetNormalizeAndTranslate(t *testing.T) {
	prev := Current()
	t.Cleanup(func() { Set(prev) })

	if got := Normalize("tr_TR.UTF-8"); got != "tr" {
		t.Fatalf("Normalize(tr_TR.UTF-8) = %q, want %q", got, "tr")
	}
	if !IsValid("FR") {
		t.Fatal("expected FR to be valid")
	}
	if IsValid("xx") {
		t.Fatal("expected xx to be invalid")
	}

	if !Set("tr") {
		t.Fatal("Set(tr) failed")
	}
	if got := Current(); got != "tr" {
		t.Fatalf("Current() = %q, want %q", got, "tr")
	}
	if got := T("wizard.step_of", 2, 3); got != "Adım 2 / 3" {
		t.Fatalf("T(wizard.step_of, 2, 3) = %q, want %q", got, "Adım 2 / 3")
	}
	if got := T("nonexistent.key"); got != "nonexistent.key" {
		t.Fatalf("T(nonexistent.key) = %q, want %q", got, "nonexistent.key")
	}
}
