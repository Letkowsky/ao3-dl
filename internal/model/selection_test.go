package model

import (
	"reflect"
	"testing"
)

func TestParseChapterSelection(t *testing.T) {
	tests := []struct {
		name    string
		expr    string
		total   int
		want    []int
		wantErr bool
	}{
		{name: "all keyword", expr: "all", total: 5, want: []int{1, 2, 3, 4, 5}},
		{name: "all uppercase", expr: " ALL ", total: 3, want: []int{1, 2, 3}},
		{name: "asterisk", expr: "*", total: 2, want: []int{1, 2}},
		{name: "single chapter", expr: "3", total: 10, want: []int{3}},
		{name: "closed range", expr: "2-5", total: 10, want: []int{2, 3, 4, 5}},
		{name: "open-ended range", expr: "7-", total: 10, want: []int{7, 8, 9, 10}},
		{name: "mixed deduplicated sorted", expr: "8, 1, 3-5, 4, 2", total: 10, want: []int{1, 2, 3, 4, 5, 8}},
		{name: "space separated", expr: "1 4 6-7", total: 10, want: []int{1, 4, 6, 7}},
		{name: "empty error", expr: "   ", total: 5, wantErr: true},
		{name: "zero chapter error", expr: "0", total: 5, wantErr: true},
		{name: "out of bounds single", expr: "6", total: 5, wantErr: true},
		{name: "out of bounds range", expr: "2-9", total: 5, wantErr: true},
		{name: "reversed range", expr: "5-2", total: 10, wantErr: true},
		{name: "missing start range", expr: "-3", total: 5, wantErr: true},
		{name: "bad token", expr: "foo", total: 5, wantErr: true},
		{name: "multi dash range", expr: "1-2-3", total: 5, wantErr: true},
		{name: "invalid total", expr: "1", total: 0, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseChapterSelection(tc.expr, tc.total)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for expr=%q total=%d, got %v", tc.expr, tc.total, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFormatChapterRange(t *testing.T) {
	tests := []struct {
		in   []int
		want string
	}{
		{in: nil, want: ""},
		{in: []int{4}, want: "4"},
		{in: []int{1, 2, 3, 5, 7, 8, 8}, want: "1-3, 5, 7-8"},
		{in: []int{10, 2, 3, 1}, want: "1-3, 10"},
	}
	for _, tc := range tests {
		if got := FormatChapterRange(tc.in); got != tc.want {
			t.Errorf("FormatChapterRange(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDefaultOutputFilename(t *testing.T) {
	w := &Work{
		ID:      "12345678",
		Title:   "Stars: A/B & Dust?",
		Authors: []string{"Jane_Doe"},
		ChapterIndex: []ChapterMeta{
			{Number: 1, Title: "One"},
			{Number: 2, Title: "Two"},
			{Number: 3, Title: "Three"},
		},
	}

	full := DefaultOutputFilename(w, ExportOptions{Format: FormatEPUB, AllChapters: true})
	if want := "Stars A B & Dust - Jane_Doe.epub"; full != want {
		t.Errorf("full filename = %q, want %q", full, want)
	}

	partial := DefaultOutputFilename(w, ExportOptions{Format: FormatAZW3, AllChapters: false, SelectedChapters: []int{1, 3}})
	if want := "Stars A B & Dust - Jane_Doe (Ch 1, 3).azw3"; partial != want {
		t.Errorf("partial filename = %q, want %q", partial, want)
	}
}
