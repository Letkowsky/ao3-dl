package ao3

import "testing"

func TestParseWorkURL(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantID    string
		wantCanon string
		wantErr   bool
	}{
		{
			name:      "full work query",
			raw:       "https://archiveofourown.org/works/12345678?view_full_work=true",
			wantID:    "12345678",
			wantCanon: "https://archiveofourown.org/works/12345678",
		},
		{
			name:      "chapter URL",
			raw:       "https://archiveofourown.org/works/12345678/chapters/7654321#workskin",
			wantID:    "12345678",
			wantCanon: "https://archiveofourown.org/works/12345678",
		},
		{
			name:      "collection work URL",
			raw:       "https://archiveofourown.org/collections/favorites/works/123456",
			wantID:    "123456",
			wantCanon: "https://archiveofourown.org/works/123456",
		},
		{
			name:      "ao3.org mirror without scheme",
			raw:       "ao3.org/works/99999",
			wantID:    "99999",
			wantCanon: "https://archiveofourown.org/works/99999",
		},
		{
			name:      "bare numeric ID",
			raw:       "12345678",
			wantID:    "12345678",
			wantCanon: "https://archiveofourown.org/works/12345678",
		},
		{
			name:      "download subdomain URL",
			raw:       "https://download.archiveofourown.org/downloads/12345678/work.epub",
			wantID:    "12345678",
			wantCanon: "https://archiveofourown.org/works/12345678",
		},
		{name: "empty", raw: "   ", wantErr: true},
		{name: "wrong host", raw: "https://example.com/works/12345678", wantErr: true},
		{name: "series URL", raw: "https://archiveofourown.org/series/99", wantErr: true},
		{name: "user URL", raw: "https://archiveofourown.org/users/Jane_Doe", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, canon, err := ParseWorkURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got id=%q", tc.raw, id)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.raw, err)
			}
			if id != tc.wantID || canon != tc.wantCanon {
				t.Fatalf("got (%q, %q), want (%q, %q)", id, canon, tc.wantID, tc.wantCanon)
			}
		})
	}
}
