package ipaudit

import "testing"

func good(axis Axis, kind Kind) Finding {
	return Finding{Axis: axis, Kind: kind, Signal: SignalGood, Note: "clean"}
}

func TestTopGradeNeedsIndependentEvidence(t *testing.T) {
	cases := []struct {
		name     string
		findings []Finding
		grade    Grade
	}{
		{"one reputation family and two live passes", []Finding{good(AxisReputation, KindProxyIntel), good(AxisReputation, KindProxyIntel),
			good(AxisLive, ""), good(AxisLive, "")}, GradeB},
		{"two families but one live pass", []Finding{good(AxisReputation, KindProxyIntel), good(AxisReputation, KindBlocklist),
			good(AxisLive, "")}, GradeB},
		{"two families and two live passes", []Finding{good(AxisReputation, KindProxyIntel), good(AxisReputation, KindBlocklist),
			good(AxisLive, ""), good(AxisLive, "")}, GradeA},
		{"type findings alone grade nothing", []Finding{{Axis: AxisType, Check: CheckIPUsage, Value: "hosting", Signal: SignalInfo}}, GradeUnknown},
		{"info findings grade nothing", []Finding{{Axis: AxisReputation, Signal: SignalInfo}}, GradeUnknown},
	}
	for _, test := range cases {
		if got := judgeQuality(test.findings).Grade; got != test.grade {
			t.Errorf("%s: grade %s, want %s", test.name, got, test.grade)
		}
	}
}

func TestTypeVerdictReadsBothLevels(t *testing.T) {
	vote := func(source string, check Check, class NetClass) Finding {
		return Finding{Axis: AxisType, Source: source, Check: check, Value: string(class)}
	}
	cases := []struct {
		name     string
		findings []Finding
		want     IPType
	}{
		{"isp asn with hosted ip is pseudo-residential", []Finding{vote("a", CheckASNUsage, NetISP), vote("b", CheckIPUsage, NetHosting)}, TypePseudo},
		{"hosting asn is datacenter", []Finding{vote("a", CheckASNUsage, NetHosting), vote("b", CheckIPUsage, NetHosting)}, TypeDatacenter},
		{"isp asn and isp ip is residential", []Finding{vote("a", CheckASNUsage, NetISP), vote("b", CheckIPUsage, NetResidential)}, TypeResidential},
		{"mobile ip is mobile", []Finding{vote("a", CheckASNUsage, NetISP), vote("b", CheckIPUsage, NetMobile)}, TypeMobile},
		{"asn alone with an isp label stays unknown", []Finding{vote("a", CheckASNUsage, NetISP)}, TypeUnknown},
		{"nothing is unknown", nil, TypeUnknown},
	}
	for _, test := range cases {
		if got := judgeType(test.findings).Type; got != test.want {
			t.Errorf("%s: %s, want %s", test.name, got, test.want)
		}
	}
}
