package aikit

import (
	"github.com/nanolathe-gg/nanolathe/internal/ai"
	"github.com/nanolathe-gg/nanolathe/internal/aikit/core"
)

var survivalDefaults = survivalDefaultsMap(nil)

func UtilityParams(params map[string]string) map[string]string {
	return UtilityParamsWithConfig(nil, params)
}

func ValidateParams(params map[string]string) error {
	return ValidateParamsWithConfig(nil, params)
}

func ValidateParamsText(text string) (map[string]string, error) {
	return ValidateParamsTextWithConfig(nil, text)
}

func controllerBrain(params string) *core.Brain {
	return controllerBrainWithConfig(nil, params)
}

func survivalBrain(info *ai.SurvivalInfo, player uint8, configured map[string]string) *core.Brain {
	return survivalBrainWithConfig(nil, info, player, configured)
}

func survivalParams(configured map[string]string) map[string]string {
	return survivalParamsWithConfig(nil, configured)
}
