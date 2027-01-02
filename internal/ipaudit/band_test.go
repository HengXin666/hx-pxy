package ipaudit

import "testing"

func TestBandOf(t *testing.T) {
	cases := []struct {
		name   string
		ipType IPType
		origin Origin
		grade  Grade
		want   Band
	}{
		{"native residential A", TypeResidential, OriginNative, GradeA, BandNativeResidential},
		{"native mobile B", TypeMobile, OriginNative, GradeB, BandNativeResidential},
		{"broadcast residential A is only clean", TypeResidential, OriginBroadcast, GradeA, BandClean},
		{"residential with unknown origin is only clean", TypeResidential, OriginUnknown, GradeB, BandClean},
		{"native datacenter A is clean", TypeDatacenter, OriginNative, GradeA, BandClean},
		{"pseudo residential native B is clean", TypePseudo, OriginNative, GradeB, BandClean},
		{"C is fair", TypeResidential, OriginNative, GradeC, BandFair},
		{"D is polluted", TypeDatacenter, OriginBroadcast, GradeD, BandPolluted},
		{"F is polluted", TypeResidential, OriginNative, GradeF, BandPolluted},
		{"unknown grade is unknown", TypeResidential, OriginNative, GradeUnknown, BandUnknown},
		{"empty grade is unknown", "", "", "", BandUnknown},
		{"unknown type with A is clean", TypeUnknown, OriginUnknown, GradeA, BandClean},
	}
	for _, c := range cases {
		if got := BandOf(c.ipType, c.origin, c.grade); got != c.want {
			t.Errorf("%s: BandOf(%q, %q, %q) = %q, want %q", c.name, c.ipType, c.origin, c.grade, got, c.want)
		}
	}
}

func TestBandLabels(t *testing.T) {
	for _, info := range Bands {
		if BandLabel(info.ID) == "" {
			t.Errorf("band %q has no label", info.ID)
		}
	}
	if BandLabel("nope") != "" {
		t.Error("unknown id should have no label")
	}
}
