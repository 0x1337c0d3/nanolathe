package gpurender

import (
	"fmt"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/nanolathe-gg/nanolathe/internal/drawlist"
)

func newParticle2DShader() (*ebiten.Shader, error) {
	s, err := compileShader(particle2DShaderSource())
	if err != nil {
		return nil, fmt.Errorf("gpurender: compile particle2D shader: %w", err)
	}
	return s, nil
}

func newParticle3DShader() (*ebiten.Shader, error) {
	s, err := compileShader(particle3DShaderSource())
	if err != nil {
		return nil, fmt.Errorf("gpurender: compile particle3D shader: %w", err)
	}
	return s, nil
}

// sharedParticleKageCore defines the ALU-only procedural noise, blackbody
// radiation curve, 3D hemisphere normal lighting, and unified premultiplied
// emissive + absorptive evaluators shared by both 2D and 3D particle shaders.
//
// Output convention under BlendSourceOver (One, OneMinusSrcAlpha):
//
//	vec4(albedo * alpha + emissive, alpha)
//
// Pure additive sparks/flashes/plasma return alpha == 0; absorptive sun-lit
// smoke/steam return emissive == 0; cooling fireballs transition continuously
// from incandescent emission into dark absorptive charcoal soot.
func sharedParticleKageCore() string {
	return `
const kindFireball = ` + fmt.Sprint(drawlist.ParticleFireball) + `
const kindFlash = ` + fmt.Sprint(drawlist.ParticleFlash) + `
const kindShockwave = ` + fmt.Sprint(drawlist.ParticleShockwave) + `
const kindEmber = ` + fmt.Sprint(drawlist.ParticleEmber) + `
const kindSmoke = ` + fmt.Sprint(drawlist.ParticleSmoke) + `
const kindSteam = ` + fmt.Sprint(drawlist.ParticleSteam) + `
const kindFlame = ` + fmt.Sprint(drawlist.ParticleFlame) + `
const kindNanoBeam = ` + fmt.Sprint(drawlist.ParticleNanoBeam) + `
const kindNanoMote = ` + fmt.Sprint(drawlist.ParticleNanoMote) + `
const kindNanoSpark = ` + fmt.Sprint(drawlist.ParticleNanoSpark) + `
const kindLaserBeam = ` + fmt.Sprint(drawlist.ParticleLaserBeam) + `
const kindLightningArc = ` + fmt.Sprint(drawlist.ParticleLightningArc) + `
const kindPlasmaBolt = ` + fmt.Sprint(drawlist.ParticlePlasmaBolt) + `
const kindShadowDisc = ` + fmt.Sprint(drawlist.ParticleShadowDisc) + `

func hash21(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * vec3(0.1031, 0.1030, 0.0973))
	d := dot(p3, vec3(p3.y+33.33, p3.z+33.33, p3.x+33.33))
	p3 += vec3(d)
	return fract((p3.x + p3.y) * p3.z)
}

func vnoise(p vec2) float {
	i := floor(p)
	f := fract(p)
	u := f * f * (vec2(3.0) - 2.0*f)
	a := hash21(i)
	b := hash21(i + vec2(1.0, 0.0))
	c := hash21(i + vec2(0.0, 1.0))
	d := hash21(i + vec2(1.0, 1.0))
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func fbm3(p vec2) float {
	v := 0.533 * vnoise(p)
	v += 0.300 * vnoise(p*2.07 + vec2(17.3, 9.2))
	v += 0.167 * vnoise(p*4.19 - vec2(5.7, 21.1))
	return v
}

func blackbodyRGB(temp float) vec3 {
	t := clamp(temp, 0.0, 1.45)
	c0 := vec3(0.08, 0.02, 0.01)
	c1 := vec3(0.76, 0.12, 0.03)
	c2 := vec3(1.08, 0.50, 0.09)
	c3 := vec3(1.22, 0.94, 0.48)
	c4 := vec3(1.32, 1.30, 1.24)
	rgb := mix(c0, c1, smoothstep(0.04, 0.34, t))
	rgb = mix(rgb, c2, smoothstep(0.30, 0.68, t))
	rgb = mix(rgb, c3, smoothstep(0.64, 1.02, t))
	rgb = mix(rgb, c4, smoothstep(0.98, 1.38, t))
	return rgb
}

func evalProceduralParticle(uv vec2, kind int, age, seed, opacity, segLen float, rgb vec3) vec4 {
	if opacity <= 0.001 {
		return vec4(0.0)
	}

	if kind == kindFireball {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		r := sqrt(r2)
		np := uv*2.65 + vec2(seed*19.7, -age*2.25+seed*7.3)
		n := fbm3(np)
		nf := vnoise(uv*6.1 - vec2(seed*11.3, age*4.2))
		dome := sqrt(max(1.0-r2, 0.0))
		erode := mix(0.14, 0.70, age*age)
		density := clamp((dome-erode+(n-0.45)*0.64+(nf-0.5)*0.22)*1.70, 0.0, 1.0)
		density *= smoothstep(1.0, 0.70, r)
		if density <= 0.002 {
			return vec4(0.0)
		}
		rem := max(1.0-age, 0.0)
		cool := rem * sqrt(rem)
		temp := cool * (0.42 + 0.94*density*(0.64+0.56*n))
		fireRGB := blackbodyRGB(temp) * mix(vec3(1.0), max(rgb, vec3(0.2)), 0.24)
		heatGlow := smoothstep(0.12, 0.56, temp)
		emissive := fireRGB * heatGlow * (1.28 * density) * opacity
		sootAlpha := clamp(density*(1.0-heatGlow*0.58)*(1.0-smoothstep(0.74, 1.0, age))*0.80*opacity, 0.0, 0.84)
		sootAlbedo := vec3(0.075, 0.070, 0.068)
		return vec4(sootAlbedo*sootAlpha+emissive, sootAlpha)
	}

	if kind == kindFlash {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		r := sqrt(r2)
		omr := 1.0 - r
		core := (omr * omr) / (1.0 + 13.0*r2)
		p1 := uv.y
		p2 := uv.x*0.8660254 - uv.y*0.5
		p3 := uv.x*0.8660254 + uv.y*0.5
		spikes := (1.0/(1.0+p1*p1*210.0) + 1.0/(1.0+p2*p2*240.0) + 1.0/(1.0+p3*p3*240.0)) * omr * omr * 0.24
		fade := (1.0 - age) * (1.0 - age)
		hotRGB := mix(rgb, vec3(1.28, 1.25, 1.18), clamp(core*1.7, 0.0, 1.0))
		return vec4(hotRGB*(core*2.35+spikes)*fade*opacity, 0.0)
	}

	if kind == kindShockwave {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		r := sqrt(r2)
		ringR := 0.85
		w := mix(0.24, 0.10, age)
		n := vnoise(uv*4.6 + vec2(seed*13.1, age*2.1))
		lead := smoothstep(ringR-w, ringR, r) * (1.0 - smoothstep(ringR, min(ringR+w*0.38, 1.0), r))
		rem := max(1.0-age, 0.0)
		fade := rem * sqrt(rem) * (0.72 + 0.45*n)
		alpha := clamp(lead*fade*0.20*opacity, 0.0, 0.45)
		emissive := rgb * (lead * fade * 0.95 * opacity)
		return vec4(rgb*0.60*alpha+emissive, alpha)
	}

	if kind == kindEmber || kind == kindNanoSpark {
		clampedU := clamp(uv.x, 0.0, segLen)
		d := length(vec2(uv.x-clampedU, uv.y))
		if d > 1.0 {
			return vec4(0.0)
		}
		tAlong := 1.0
		if segLen > 0.001 {
			tAlong = clamp(uv.x/segLen, 0.0, 1.0)
		}
		taper := mix(0.42, 1.0, tAlong)
		effD := d / taper
		if effD > 1.0 {
			return vec4(0.0)
		}
		omd := max(1.0-effD, 0.0)
		core := omd * omd * sqrt(omd)
		alongFade := mix(0.20, 1.0, tAlong*tAlong)
		lifeFade := max(1.0-age*age, 0.0)
		sparkRGB := mix(rgb, vec3(1.32, 1.28, 1.20), clamp(core*tAlong*0.76, 0.0, 1.0))
		return vec4(sparkRGB*(core*alongFade*lifeFade*1.80*opacity), 0.0)
	}

	if kind == kindSmoke || kind == kindSteam {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		baseP := uv*2.35 + vec2(seed*23.1, -age*0.95+seed*11.7)
		n := fbm3(baseP)
		nx := fbm3(baseP+vec2(0.18, 0.0)) - n
		ny := fbm3(baseP+vec2(0.0, 0.18)) - n
		dome := 1.0 - r2
		fadeIn := smoothstep(0.0, 0.11, age)
		erode := mix(0.07, 0.78, age*age)
		billow := smoothstep(erode, min(erode+0.48, 1.02), dome*(0.52+0.74*n))
		alpha := billow * fadeIn * (1.0 - smoothstep(0.76, 1.0, age)) * opacity
		if alpha <= 0.002 {
			return vec4(0.0)
		}

		nz := sqrt(max(1.0-r2, 0.04))
		norm := normalize(vec3(uv.x-nx*2.5, nz, uv.y-ny*2.5))
		sunDot := clamp(dot(norm, vec3(-0.45, 0.78, -0.43)), 0.0, 1.0)
		skyFill := 0.44 + 0.28*norm.y

		if kind == kindSteam {
			alpha *= 0.66
			albedo := vec3(0.84, 0.88, 0.92) * max(rgb, vec3(0.75)) * (skyFill*0.76 + sunDot*0.52)
			return vec4(clamp(albedo, vec3(0.0), vec3(1.1))*alpha, alpha)
		}
		lit := vec3(0.14, 0.15, 0.17)*skyFill + vec3(0.32, 0.31, 0.30)*sunDot
		under := rgb * clamp(-norm.y*0.55+0.48, 0.0, 1.0) * (1.0 - 0.45*sqrt(r2))
		return vec4((lit+under*0.95)*alpha, alpha)
	}

	if kind == kindFlame {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		n := fbm3(uv*2.85 + vec2(seed*17.1, -age*3.6))
		density := clamp((1.0-r2)*(0.48+0.86*n)-age*0.42, 0.0, 1.0)
		if density <= 0.002 {
			return vec4(0.0)
		}
		temp := clamp((1.0-age*0.72)*(0.52+0.84*density), 0.0, 1.38)
		emissive := blackbodyRGB(temp) * density * max(1.0-age*0.65, 0.0) * 1.40 * opacity
		return vec4(emissive, 0.0)
	}

	if kind == kindNanoBeam {
		clampedU := clamp(uv.x, 0.0, segLen)
		d := length(vec2(uv.x-clampedU, uv.y))
		if d > 1.0 {
			return vec4(0.0)
		}
		tAlong := clamp(uv.x/max(segLen, 0.001), 0.0, 1.0)
		wave1 := sin(uv.x*0.58 - age*18.849556 + seed*6.283185)
		wave2 := cos(uv.x*1.18 - age*31.415927 + seed*12.56637)
		env := sin(tAlong * 3.1415927)
		wiggle := uv.y + 0.17*wave1*(0.28+0.72*env)
		omd := max(1.0-d, 0.0)
		core := (1.0 / (1.0 + wiggle*wiggle*24.0)) * omd * omd
		aura := omd * omd * (0.52 + 0.34*wave2)
		endTap := 0.25 + 0.75*smoothstep(0.0, 0.07, tAlong)*(1.0-smoothstep(0.93, 1.0, tAlong))
		plasmaRGB := mix(rgb, vec3(1.26, 1.32, 1.28), clamp(core*0.82, 0.0, 1.0))
		return vec4(plasmaRGB*(core*0.92+aura*0.40)*endTap*opacity, 0.0)
	}

	if kind == kindLaserBeam {
		clampedU := clamp(uv.x, 0.0, segLen)
		d := length(vec2(uv.x-clampedU, uv.y))
		if d > 1.0 {
			return vec4(0.0)
		}
		omd := max(1.0-d, 0.0)
		pulse := 0.90 + 0.14*sin(uv.x*0.85-age*25.13274+seed*6.283185)
		core := (1.0 / (1.0 + d*d*9.5)) * omd
		inner := omd * omd
		sheath := omd * pulse
		beamRGB := mix(rgb, vec3(1.38, 1.36, 1.32), clamp(core*0.88, 0.0, 1.0))
		return vec4(beamRGB*(core*1.65+inner*0.85+sheath*0.45)*opacity, 0.0)
	}

	if kind == kindLightningArc {
		clampedU := clamp(uv.x, 0.0, segLen)
		d := length(vec2(uv.x-clampedU, uv.y))
		if d > 1.0 {
			return vec4(0.0)
		}
		tAlong := clamp(uv.x/max(segLen, 0.001), 0.0, 1.0)
		pin := smoothstep(0.0, 0.18, tAlong) * (1.0 - smoothstep(0.82, 1.0, tAlong))
		n1 := vnoise(vec2(uv.x*2.6+seed*37.0, age*34.0)) - 0.5
		n2 := vnoise(vec2(uv.x*6.3-seed*19.0, age*52.0)) - 0.5
		jiggle := uv.y + (n1*0.36+n2*0.15)*pin
		arcD := length(vec2(uv.x-clampedU, jiggle))
		omd := max(1.0-d, 0.0)
		core := (1.0 / (1.0 + arcD*arcD*12.0)) * max(1.0-arcD, 0.0)
		corona := omd * omd * (0.68 + 0.48*abs(n1))
		nodeHot := (1.0 - smoothstep(0.0, 0.22, tAlong) + smoothstep(0.78, 1.0, tAlong)) * omd * omd * 0.42
		arcRGB := mix(rgb, vec3(1.38, 1.40, 1.45), clamp(core*0.95+nodeHot*0.5, 0.0, 1.0))
		return vec4(arcRGB*(core*1.85+corona*0.75+nodeHot)*opacity, 0.0)
	}

	if kind == kindPlasmaBolt {
		clampedU := clamp(uv.x, 0.0, segLen)
		d := length(vec2(uv.x-clampedU, uv.y))
		if d > 1.0 {
			return vec4(0.0)
		}
		tAlong := 1.0
		if segLen > 0.001 {
			tAlong = clamp(uv.x/segLen, 0.0, 1.0)
		}
		taper := mix(0.28, 1.0, sqrt(tAlong))
		turb := (vnoise(vec2(uv.x*2.9-age*18.0+seed*23.0, uv.y*3.2)) - 0.5) * 0.20 * (1.0 - tAlong)
		effD := abs(d+turb) / taper
		if effD > 1.0 {
			return vec4(0.0)
		}
		omd := max(1.0-effD, 0.0)
		core := omd * omd * omd * mix(0.35, 1.18, tAlong*tAlong)
		wake := omd * sqrt(omd) * mix(0.42, 0.96, tAlong)
		boltRGB := mix(rgb, vec3(1.36, 1.32, 1.22), clamp(core*0.95, 0.0, 1.0))
		return vec4(boltRGB*(core*1.48+wake*0.66)*opacity, 0.0)
	}

	if kind == kindShadowDisc {
		r2 := dot(uv, uv)
		if r2 > 1.0 {
			return vec4(0.0)
		}
		a := clamp(smoothstep(1.0, 0.18, sqrt(r2))*0.44*opacity, 0.0, 0.55)
		return vec4(0.0, 0.0, 0.0, a)
	}

	// kindNanoMote: velocity-elongated plasma capsule with hot white-tinted core.
	clampedU := clamp(uv.x, 0.0, segLen)
	d := length(vec2(uv.x-clampedU, uv.y))
	if d > 1.0 {
		return vec4(0.0)
	}
	shimmer := 0.84 + 0.26*vnoise(uv*3.1+vec2(seed*15.3, age*6.2))
	omd := max(1.0-d, 0.0)
	core := omd * omd * omd
	corona := omd * sqrt(omd) * 0.54
	moteRGB := mix(rgb, vec3(1.26, 1.32, 1.26), clamp(core*0.85, 0.0, 1.0))
	return vec4(moteRGB*(core*1.32+corona)*shimmer*opacity, 0.0)
}
`
}

func particle2DShaderSource() string {
	return `//kage:unit pixels

package main
` + sharedParticleKageCore() + `
func Fragment(dstPos vec4, srcPos vec2, color vec4, custom vec4) vec4 {
	uv := srcPos - imageSrc0Origin()
	kind := int(floor(custom.w + 0.5))
	return evalProceduralParticle(uv, kind, custom.x, custom.y, color.a, custom.z, color.rgb)
}
`
}

// particle3DShaderSource samples the 24-bit GPU depth buffer in Source 3 for
// per-pixel occlusion AND soft-particle optical depth feathering against
// terrain slopes, water, and 3DO hulls.
func particle3DShaderSource() string {
	return `//kage:unit pixels

package main

var DepthScale float
` + sharedParticleKageCore() + `
func Fragment(dstPos vec4, srcPos vec2, color vec4, custom vec4) vec4 {
	px := floor(dstPos.xy-imageDstOrigin()) + vec2(0.5)
	storedRGB := imageSrc3AtFromSrc0Pos(imageSrc0Origin() + px).rgb
	storedDepth := dot(floor(storedRGB*255.0+vec3(0.5)), vec3(65536.0, 256.0, 1.0))
	depth := clamp(custom.w, 0.0, 16777215.0)
	if storedDepth > 0.5 && depth+16.0 < storedDepth {
		discard()
		return vec4(0.0)
	}

	invZ := max(custom.z, 1e-7)
	uv := (srcPos - imageSrc0Origin()) / invZ

	segLen := max(custom.y, 0.0)
	softWorld := 3.5
	if custom.y < 0.0 {
		softWorld = -custom.y
	}
	soft := 1.0
	if storedDepth > 0.5 && DepthScale > 0.0 {
		zc := 1.0 / invZ
		deltaInvZ := max(invZ-1.0/(zc+softWorld), 0.0)
		softSpan24 := max(deltaInvZ*DepthScale, 24.0)
		// storedDepth is larger for closer geometry (1/z encoding): a fragment in
		// front of an opaque surface has depth >= storedDepth, and feathers smoothly
		// to 0 as it meets the surface.
		diff := depth - storedDepth + 16.0
		soft = clamp(diff/softSpan24, 0.0, 1.0)
	}
	if soft <= 0.002 {
		discard()
		return vec4(0.0)
	}

	kind := int(floor(color.a * 0.5))
	opacity := clamp(color.a-float(kind)*2.0, 0.0, 1.0)
	seed := floor(custom.x) / 2047.0
	age := fract(custom.x)

	out := evalProceduralParticle(uv, kind, age, seed, opacity, segLen, color.rgb)
	return out * soft
}
`
}
