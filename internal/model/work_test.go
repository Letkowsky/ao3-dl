package model

import (
	"reflect"
	"testing"
)

func TestMatureOrSensitiveContent(t *testing.T) {
	tests := []struct {
		name        string
		work        *Work
		wantReasons []string
		wantFlag    bool
	}{
		{
			name:        "nil work",
			work:        nil,
			wantReasons: nil,
			wantFlag:    false,
		},
		{
			name: "general audiences no warnings",
			work: &Work{
				Rating:   []string{"General Audiences"},
				Warnings: []string{"No Archive Warnings Apply"},
			},
			wantReasons: nil,
			wantFlag:    false,
		},
		{
			name: "teen audiences lowercase no warnings",
			work: &Work{
				Rating:   []string{"teen and up audiences"},
				Warnings: []string{"No Archive Warnings Apply"},
			},
			wantReasons: nil,
			wantFlag:    false,
		},
		{
			name: "teen audiences empty warnings",
			work: &Work{
				Rating: []string{"Teen And Up Audiences"},
			},
			wantReasons: nil,
			wantFlag:    false,
		},
		{
			name: "mature rating no warnings",
			work: &Work{
				Rating:   []string{"Mature"},
				Warnings: []string{"No Archive Warnings Apply"},
			},
			wantReasons: []string{"Rating: Mature"},
			wantFlag:    true,
		},
		{
			name: "explicit rating no warnings",
			work: &Work{
				Rating:   []string{"Explicit"},
				Warnings: []string{"No Archive Warnings Apply"},
			},
			wantReasons: []string{"Rating: Explicit"},
			wantFlag:    true,
		},
		{
			name: "not rated no warnings",
			work: &Work{
				Rating:   []string{"Not Rated"},
				Warnings: []string{"No Archive Warnings Apply"},
			},
			wantReasons: []string{"Rating: Not Rated"},
			wantFlag:    true,
		},
		{
			name: "general creator chose not to use archive warnings",
			work: &Work{
				Rating:   []string{"General Audiences"},
				Warnings: []string{"Creator Chose Not To Use Archive Warnings"},
			},
			wantReasons: []string{"Archive Warning: Creator Chose Not To Use Archive Warnings"},
			wantFlag:    true,
		},
		{
			name: "teen choose not to use archive warnings",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Choose Not To Use Archive Warnings"},
			},
			wantReasons: []string{"Archive Warning: Choose Not To Use Archive Warnings"},
			wantFlag:    true,
		},
		{
			name: "teen graphic violence",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Graphic Depictions Of Violence"},
			},
			wantReasons: []string{"Archive Warning: Graphic Depictions Of Violence"},
			wantFlag:    true,
		},
		{
			name: "teen major character death",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Major Character Death"},
			},
			wantReasons: []string{"Archive Warning: Major Character Death"},
			wantFlag:    true,
		},
		{
			name: "teen rape non-con",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Rape/Non-Con"},
			},
			wantReasons: []string{"Archive Warning: Rape/Non-Con"},
			wantFlag:    true,
		},
		{
			name: "teen underage sex",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Underage Sex"},
			},
			wantReasons: []string{"Archive Warning: Underage Sex"},
			wantFlag:    true,
		},
		{
			name: "teen legacy underage",
			work: &Work{
				Rating:   []string{"Teen And Up Audiences"},
				Warnings: []string{"Underage"},
			},
			wantReasons: []string{"Archive Warning: Underage"},
			wantFlag:    true,
		},
		{
			name: "combined explicit and violence",
			work: &Work{
				Rating:   []string{"Explicit"},
				Warnings: []string{"Graphic Depictions Of Violence"},
			},
			wantReasons: []string{"Rating: Explicit", "Archive Warning: Graphic Depictions Of Violence"},
			wantFlag:    true,
		},
		{
			name: "multiple warnings mixed with none",
			work: &Work{
				Rating:   []string{"General Audiences"},
				Warnings: []string{"No Archive Warnings Apply", "Major Character Death"},
			},
			wantReasons: []string{"Archive Warning: Major Character Death"},
			wantFlag:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotReasons := tc.work.MatureOrSensitiveReasons()
			if !reflect.DeepEqual(gotReasons, tc.wantReasons) {
				t.Errorf("MatureOrSensitiveReasons() = %v, want %v", gotReasons, tc.wantReasons)
			}
			if gotFlag := tc.work.HasMatureOrSensitiveContent(); gotFlag != tc.wantFlag {
				t.Errorf("HasMatureOrSensitiveContent() = %v, want %v", gotFlag, tc.wantFlag)
			}
		})
	}
}
