package content

import "testing"

func TestModernAIValidateRejectsInvalidUnitOverrides(t *testing.T) {
	if err := DefaultModernAIConfig().Validate(); err != nil {
		t.Fatalf("DefaultModernAIConfig().Validate() = %v, want nil", err)
	}

	cases := []struct {
		name string
		ovs  []ModernAIUnitOverride
	}{
		{name: "empty_key", ovs: []ModernAIUnitOverride{{Key: "", WeightPermille: 1000, DPSPermille: 1000}}},
		{name: "whitespace_key", ovs: []ModernAIUnitOverride{{Key: "   ", WeightPermille: 1000, DPSPermille: 1000}}},
		{name: "duplicate_key", ovs: []ModernAIUnitOverride{
			{Key: "armpw", WeightPermille: 1000, DPSPermille: 1000},
			{Key: "ARMPW", WeightPermille: 500, DPSPermille: 500},
		}},
		{name: "negative_weight", ovs: []ModernAIUnitOverride{{Key: "armpw", WeightPermille: -1, DPSPermille: 1000}}},
		{name: "negative_dps", ovs: []ModernAIUnitOverride{{Key: "armpw", WeightPermille: 1000, DPSPermille: -1}}},
		{name: "overflow_weight", ovs: []ModernAIUnitOverride{{Key: "armpw", WeightPermille: 100001, DPSPermille: 1000}}},
		{name: "overflow_dps", ovs: []ModernAIUnitOverride{{Key: "armpw", WeightPermille: 1000, DPSPermille: 100001}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultModernAIConfig()
			cfg.UnitOverrides = tc.ovs
			if err := cfg.Validate(); err == nil {
				t.Fatalf("Validate() accepted invalid UnitOverrides %+v", tc.ovs)
			}
			if _, err := DecodeModernAI(EncodeModernAI(cfg)); err == nil {
				t.Fatalf("DecodeModernAI() accepted invalid UnitOverrides %+v", tc.ovs)
			}
		})
	}

	valid := DefaultModernAIConfig()
	valid.UnitOverrides = []ModernAIUnitOverride{
		{Key: "armpw", WeightPermille: 0, DPSPermille: 0},
		{Key: "armcom", WeightPermille: 100000, DPSPermille: 100000},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Validate() rejected valid boundary UnitOverrides: %v", err)
	}
	if _, err := DecodeModernAI(EncodeModernAI(valid)); err != nil {
		t.Fatalf("DecodeModernAI() rejected valid boundary UnitOverrides: %v", err)
	}
}
