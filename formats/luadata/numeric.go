package luadata

import (
	"math"

	"github.com/nanolathe-gg/nanolathe/internal/sim/numeric"
)

// floatToExactInt64 converts f to int64 iff f is finite and represents an exact
// signed 64-bit integer (including -0.0 -> 0). Zero raw float-to-int casts.
func floatToExactInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < -0x1p63 || f >= 0x1p63 {
		return 0, false
	}
	n := numeric.TruncateFloat64ToInt64(f)
	if float64(n) != f {
		return 0, false
	}
	return n, true
}

// cmpIntFloat performs exact Lua 5.4 comparison between int64 i and float64 f
// without precision loss around 2^53. Returns (-1/0/+1, true), or (0, false) if NaN.
func cmpIntFloat(i int64, f float64) (int, bool) {
	if math.IsNaN(f) {
		return 0, false
	}
	if f < -0x1p63 {
		return 1, true
	}
	if f >= 0x1p63 {
		return -1, true
	}
	ti := numeric.TruncateFloat64ToInt64(f)
	if i < ti {
		return -1, true
	}
	if i > ti {
		return 1, true
	}
	tf := float64(ti)
	if tf < f {
		return -1, true
	}
	if tf > f {
		return 1, true
	}
	return 0, true
}

func decomposeFloat64(v float64) (exp int, man uint64) {
	bits := math.Float64bits(v)
	rawExp := int((bits >> 52) & 0x7ff)
	rawMan := bits & ((1 << 52) - 1)
	if rawExp == 0 {
		exp = -1022
		man = rawMan
		for man&(1<<52) == 0 {
			man <<= 1
			exp--
		}
		return exp, man
	}
	return rawExp - 1023, rawMan | (1 << 52)
}

// ieeeFmod computes exact IEEE-754 remainder fmod(x, y) using pure-Go binary64
// bit decomposition (no math.Mod).
func ieeeFmod(x, y float64) float64 {
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || y == 0 {
		return math.NaN()
	}
	if math.IsInf(y, 0) {
		return x
	}
	xSign := math.Signbit(x)
	ax := math.Abs(x)
	ay := math.Abs(y)
	if ax < ay {
		return x
	}
	if ax == ay {
		return math.Copysign(0, x)
	}
	if ax == 0 {
		return x
	}

	expX, manX := decomposeFloat64(ax)
	expY, manY := decomposeFloat64(ay)

	for i := expX - expY; i > 0; i-- {
		if manX >= manY {
			manX -= manY
		}
		manX <<= 1
	}
	if manX >= manY {
		manX -= manY
	}
	if manX == 0 {
		return math.Copysign(0, x)
	}

	exp := expY
	for manX < (1 << 52) {
		manX <<= 1
		exp--
	}
	var bits uint64
	if exp >= -1022 {
		bits = (uint64(exp+1023) << 52) | (manX & ((1 << 52) - 1))
	} else {
		shift := -1022 - exp
		if shift >= 53 {
			return math.Copysign(0, x)
		}
		bits = manX >> uint(shift)
	}
	res := math.Float64frombits(bits)
	if xSign {
		res = -res
	}
	return res
}

// floatMod computes Lua 5.4 float modulo (a % b = a - floor(a/b)*b).
func floatMod(a, b float64) float64 {
	m := ieeeFmod(a, b)
	if m > 0 {
		if b < 0 {
			m += b
		}
	} else if m < 0 && b > 0 {
		m += b
	}
	return m
}

func isOddIntFloat(f float64) bool {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return false
	}
	if math.Abs(f) >= 0x1p53 {
		return false
	}
	n := numeric.TruncateFloat64ToInt64(f)
	return (n & 1) != 0
}

// powFloat64 computes x^y in pure Go with IEEE-754 special cases, exact
// exponentiation by squaring for integer exponents, math.Sqrt for +-0.5, and
// barrier-rounded polynomial ln/exp for general fractional exponents.
func powFloat64(x, y float64) float64 {
	if y == 0 || x == 1 {
		return 1
	}
	if math.IsNaN(x) || math.IsNaN(y) {
		return math.NaN()
	}
	if x == 0 {
		odd := isOddIntFloat(y)
		if y < 0 {
			if odd {
				return math.Copysign(math.Inf(1), x)
			}
			return math.Inf(1)
		}
		if odd {
			return x
		}
		return 0
	}
	if math.IsInf(y, 0) {
		ax := math.Abs(x)
		if ax == 1 {
			return 1
		}
		if (ax > 1) == (y > 0) {
			return math.Inf(1)
		}
		return 0
	}
	if math.IsInf(x, 0) {
		if x > 0 {
			if y > 0 {
				return math.Inf(1)
			}
			return 0
		}
		if y < 0 {
			if isOddIntFloat(y) {
				return math.Copysign(0, -1)
			}
			return 0
		}
		if isOddIntFloat(y) {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	if x < 0 {
		if math.Trunc(y) != y {
			return math.NaN()
		}
		mag := powFloat64(-x, y)
		if isOddIntFloat(y) {
			return -mag
		}
		return mag
	}

	if y == 0.5 {
		return math.Sqrt(x)
	}
	if y == -0.5 {
		return 1.0 / math.Sqrt(x)
	}
	if math.Trunc(y) == y && math.Abs(y) <= 0x1p53 {
		neg := y < 0
		n := uint64(numeric.TruncateFloat64ToInt64(math.Abs(y)))
		res := powUint64(x, n)
		if neg {
			return 1.0 / res
		}
		return res
	}

	lnx := pureLog(x)
	t := y * lnx
	return pureExp(t)
}

func powUint64(base float64, exp uint64) float64 {
	res := 1.0
	b := base
	for exp > 0 {
		if exp&1 != 0 {
			res *= b
		}
		exp >>= 1
		if exp > 0 {
			b *= b
		}
	}
	return res
}

// pureLog computes ln(x) for finite x > 0 without math.Log or FMA.
func pureLog(x float64) float64 {
	const (
		ln2Hi = 6.93147180369123816490e-01
		ln2Lo = 1.90821492927058770002e-10
	)
	exp, man := decomposeFloat64(x)
	// Normalize mantissa into [sqrt(0.5), sqrt(2)) for minimal |u|.
	m := math.Float64frombits((uint64(1023) << 52) | (man & ((1 << 52) - 1)))
	if m >= math.Sqrt2 {
		m *= 0.5
		exp++
	}
	u := (m - 1.0) / (m + 1.0)
	u2 := float64(u * u)

	// ln(m) = 2*u*(1 + u^2/3 + u^4/5 + ... + u^14/15)
	p := float64(u2*(1.0/15.0)) + (1.0 / 13.0)
	p = float64(u2*p) + (1.0 / 11.0)
	p = float64(u2*p) + (1.0 / 9.0)
	p = float64(u2*p) + (1.0 / 7.0)
	p = float64(u2*p) + (1.0 / 5.0)
	p = float64(u2*p) + (1.0 / 3.0)
	p = float64(u2*p) + 1.0
	lnm := float64(2.0 * float64(u*p))

	fk := float64(exp)
	hi := float64(fk * ln2Hi)
	lo := float64(fk * ln2Lo)
	return hi + (lnm + lo)
}

// pureExp computes e^x without math.Exp or FMA, using explicit float64(...) barriers.
func pureExp(x float64) float64 {
	const (
		ln2Hi    = 6.93147180369123816490e-01
		ln2Lo    = 1.90821492927058770002e-10
		invLn2   = 1.44269504088896338700e+00
		maxExpIn = 7.09782712893383973096e+02
		minExpIn = -7.45133219101941108420e+02
	)
	if math.IsNaN(x) {
		return math.NaN()
	}
	if x > maxExpIn {
		return math.Inf(1)
	}
	if x < minExpIn {
		return 0
	}

	kf := math.RoundToEven(x * invLn2)
	k := numeric.TruncateFloat64ToInt64(kf)
	r := (x - float64(kf*ln2Hi)) - float64(kf*ln2Lo)

	// exp(r) = 1 + r + r^2/2! + ... + r^13/13! with Horner barriers.
	p := float64(r*(1.0/6227020800.0)) + (1.0 / 479001600.0)
	p = float64(r*p) + (1.0 / 39916800.0)
	p = float64(r*p) + (1.0 / 3628800.0)
	p = float64(r*p) + (1.0 / 362880.0)
	p = float64(r*p) + (1.0 / 40320.0)
	p = float64(r*p) + (1.0 / 5040.0)
	p = float64(r*p) + (1.0 / 720.0)
	p = float64(r*p) + (1.0 / 120.0)
	p = float64(r*p) + (1.0 / 24.0)
	p = float64(r*p) + (1.0 / 6.0)
	p = float64(r*p) + 0.5
	p = float64(r*p) + 1.0
	er := float64(r*p) + 1.0

	return scalePow2(er, int(k))
}

func scalePow2(v float64, k int) float64 {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	exp, man := decomposeFloat64(v)
	targetExp := exp + k
	if targetExp > 1023 {
		return math.Inf(1)
	}
	if targetExp >= -1022 {
		return math.Float64frombits((uint64(targetExp+1023) << 52) | (man & ((1 << 52) - 1)))
	}
	shift := -1022 - targetExp
	if shift >= 53 {
		return 0
	}
	return math.Float64frombits(man >> uint(shift))
}

func intFloorDiv(a, b int64) (int64, error) {
	if b == 0 {
		return 0, &Error{Kind: ErrRuntime, Msg: "attempt to divide by zero"}
	}
	if b == -1 {
		return -a, nil
	}
	return numeric.FloorDiv(a, b), nil
}

func intMod(a, b int64) (int64, error) {
	if b == 0 {
		return 0, &Error{Kind: ErrRuntime, Msg: "attempt to perform 'n%0'"}
	}
	if b == -1 {
		return 0, nil
	}
	r := a % b
	if r != 0 && (r < 0) != (b < 0) {
		r += b
	}
	return r, nil
}

func shiftLeft(a, b int64) int64 {
	if b < 0 {
		if b <= -64 {
			return 0
		}
		return int64(uint64(a) >> uint64(-b))
	}
	if b >= 64 {
		return 0
	}
	return int64(uint64(a) << uint64(b))
}

func shiftRight(a, b int64) int64 {
	if b < 0 {
		if b <= -64 {
			return 0
		}
		return int64(uint64(a) << uint64(-b))
	}
	if b >= 64 {
		return 0
	}
	return int64(uint64(a) >> uint64(b))
}
