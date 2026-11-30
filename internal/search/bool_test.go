package search

import "testing"

func TestExpressionHDR(t *testing.T) {
	testCases := []struct {
		query    string
		present  bool
		value    bool
		hasError bool
	}{
		{query: "hdr:true", present: true, value: true},
		{query: "hdr:yes", present: true, value: true},
		{query: "hdr:1", present: true, value: true},
		{query: "hdr:false", present: true, value: false},
		{query: "hdr:no", present: true, value: false},
		{query: "hdr:0", present: true, value: false},
		{query: "NOT hdr:true", present: true, value: false},
		{query: "hdr:maybe", present: true, value: false, hasError: true},
		{query: "hello", present: false, value: false},
	}

	for _, tc := range testCases {
		t.Run(tc.query, func(t *testing.T) {
			query, err := Parse(tc.query)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			expr, _ := query.Expression()
			if expr.HDR.Present != tc.present {
				t.Fatalf("Present = %v, want %v", expr.HDR.Present, tc.present)
			}
			if expr.HDR.Value != tc.value {
				t.Fatalf("Value = %v, want %v", expr.HDR.Value, tc.value)
			}
			if (expr.HDR.Error != nil) != tc.hasError {
				t.Fatalf("Error = %v, want error=%v", expr.HDR.Error, tc.hasError)
			}
		})
	}
}
