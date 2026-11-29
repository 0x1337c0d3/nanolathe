package utiltac

func ValidateParam(key, value string) error {
	return ValidateParamWithConfig(nil, key, value)
}
