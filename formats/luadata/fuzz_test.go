package luadata

import "testing"

func FuzzEval(f *testing.F) {
	seeds := []string{
		`return {}`,
		`return { a = 1, b = 2.5, c = "hello", [1] = true }`,
		`local x = 0; for i = 1, 10 do x = x + i end; return x`,
		`local function f(n) if n <= 1 then return 1 end return n * f(n - 1) end; return f(5)`,
		`return string.format("%d:%s", 42, "ok")`,
		`return 2 ^ -3, -7 // 2, -5.5 % 2.0`,
		`--[[ comment ]] return [[long string]]`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	lim := Limits{
		MaxBytes:      8192,
		MaxSteps:      5000,
		MaxAllocCells: 1000,
		MaxCallDepth:  32,
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v1, err1 := Eval(data, "fuzz.lua", nil, lim)
		v2, err2 := Eval(data, "fuzz.lua", nil, lim)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("nondeterministic error state: %v vs %v", err1, err2)
		}
		if err1 == nil && v1.String() != v2.String() {
			t.Fatalf("nondeterministic result: %q vs %q", v1.String(), v2.String())
		}
	})
}
