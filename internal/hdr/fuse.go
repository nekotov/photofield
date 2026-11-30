package hdr

import (
	"errors"
	stdimage "image"
	"math"

	xdraw "golang.org/x/image/draw"
)

const fusionSigma = 0.2

type rgbImage struct {
	w, h int
	pix  []float32 // interleaved RGB, sRGB encoded 0..1
}

type plane struct {
	w, h, ch int
	pix      []float32
}

func newPlane(w, h, ch int) *plane {
	return &plane{w: w, h: h, ch: ch, pix: make([]float32, w*h*ch)}
}

// Fuse exposure-fuses images of the same scene into one preview image.
// evs are used to choose the reference frame; the lowest-exposure frame is
// used as the geometry reference, which tends to be the sharpest for aperture
// based brackets.
func Fuse(images []stdimage.Image, evs []float64) (stdimage.Image, error) {
	if len(images) < 2 {
		return nil, errors.New("need at least two images to fuse")
	}

	w, h := images[0].Bounds().Dx(), images[0].Bounds().Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("empty image")
	}
	// Keep the preview fusion bounded and fast.
	const maxEdge = 2048
	if w > maxEdge || h > maxEdge {
		scale := float64(maxEdge) / float64(max(w, h))
		w = int(float64(w) * scale)
		h = int(float64(h) * scale)
	}

	reference := 0
	if len(evs) == len(images) {
		reference = 0
		for i := 1; i < len(evs); i++ {
			if evs[i] < evs[reference] {
				reference = i
			}
		}
	}

	base := make([]*rgbImage, len(images))
	grays := make([]*plane, len(images))
	for i, img := range images {
		rgb := toRGB(img, w, h)
		base[i] = rgb
		grays[i] = rgbGray(rgb)
	}

	// Align every frame to the reference frame.
	refGrad := gradientPlane(grays[reference])
	refLevels := gradientLevels(refGrad)
	for i := range base {
		if i == reference {
			continue
		}
		srcGrad := gradientPlane(grays[i])
		srcLevels := gradientLevels(srcGrad)
		sx, sy := estimateShift(refLevels, srcLevels)
		if sx != 0 || sy != 0 {
			base[i] = shiftRGB(base[i], sx, sy)
		}
	}

	levels := pyramidLevels(w, h)
	imagesPyramids := make([][]*plane, len(base))
	weightPyramids := make([][]*plane, len(base))
	weights := make([]*plane, len(base))
	for i := range base {
		imagesPyramids[i] = laplacianPyramid(rgbToPlane(base[i]), levels)
		weights[i] = fusionWeights(base[i])
	}
	// Normalize weights per pixel across all exposures.
	pixels := w * h
	for j := 0; j < pixels; j++ {
		var sum float32
		for i := range weights {
			sum += weights[i].pix[j]
		}
		if sum > 1e-12 {
			for i := range weights {
				weights[i].pix[j] /= sum
			}
		} else {
			uniform := float32(1.0 / float64(len(weights)))
			for i := range weights {
				weights[i].pix[j] = uniform
			}
		}
	}
	for i := range base {
		weightPyramids[i] = gaussianPyramid(weights[i], levels)
	}

	fused := make([]*plane, levels)
	for l := 0; l < levels; l++ {
		src := imagesPyramids[0][l]
		fused[l] = newPlane(src.w, src.h, 3)
		for i := range base {
			wgt := weightPyramids[i][l]
			im := imagesPyramids[i][l]
			for j := 0; j < src.w*src.h; j++ {
				wp := wgt.pix[j]
				if wp == 0 {
					continue
				}
				fused[l].pix[j*3] += wp * im.pix[j*3]
				fused[l].pix[j*3+1] += wp * im.pix[j*3+1]
				fused[l].pix[j*3+2] += wp * im.pix[j*3+2]
			}
		}
	}

	cur := copyPlane(fused[levels-1])
	for l := levels - 2; l >= 0; l-- {
		up := newPlane(fused[l].w, fused[l].h, 3)
		upsampleTo(cur, up)
		for j := range up.pix {
			up.pix[j] += fused[l].pix[j]
		}
		cur = up
	}

	return planeToImage(cur), nil
}

func toRGB(img stdimage.Image, w, h int) *rgbImage {
	dst := stdimage.NewRGBA(stdimage.Rect(0, 0, w, h))
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	} else {
		xdraw.Draw(dst, dst.Bounds(), img, b.Min, xdraw.Src)
	}
	out := &rgbImage{w: w, h: h, pix: make([]float32, w*h*3)}
	for i := 0; i < w*h; i++ {
		out.pix[i*3] = float32(dst.Pix[i*4]) / 255
		out.pix[i*3+1] = float32(dst.Pix[i*4+1]) / 255
		out.pix[i*3+2] = float32(dst.Pix[i*4+2]) / 255
	}
	return out
}

func rgbGray(rgb *rgbImage) *plane {
	g := newPlane(rgb.w, rgb.h, 1)
	for i := 0; i < rgb.w*rgb.h; i++ {
		g.pix[i] = 0.2126*rgb.pix[i*3] + 0.7152*rgb.pix[i*3+1] + 0.0722*rgb.pix[i*3+2]
	}
	return g
}

func rgbToPlane(rgb *rgbImage) *plane {
	p := newPlane(rgb.w, rgb.h, 3)
	copy(p.pix, rgb.pix)
	return p
}

func gradientPlane(gray *plane) *plane {
	w, h := gray.w, gray.h
	g := newPlane(w, h, 1)
	at := func(x, y int) float32 {
		if x < 0 {
			x = 0
		}
		if x >= w {
			x = w - 1
		}
		if y < 0 {
			y = 0
		}
		if y >= h {
			y = h - 1
		}
		return gray.pix[y*w+x]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			gx := -at(x-1, y-1) + at(x+1, y-1) - 2*at(x-1, y) + 2*at(x+1, y) - at(x-1, y+1) + at(x+1, y+1)
			gy := -at(x-1, y-1) - 2*at(x, y-1) - at(x+1, y-1) + at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1)
			g.pix[y*w+x] = float32(math.Sqrt(float64(gx*gx + gy*gy)))
		}
	}
	return g
}

type gradLevels struct {
	full, half, quarter *plane
}

func gradientLevels(grad *plane) gradLevels {
	return gradLevels{
		full:    grad,
		half:    downsamplePlane(grad),
		quarter: downsamplePlane(downsamplePlane(grad)),
	}
}

func estimateShift(ref, src gradLevels) (int, int) {
	const coarseRadius = 10
	bestScore := math.Inf(-1)
	bestX, bestY := 0, 0
	for sy := -coarseRadius; sy <= coarseRadius; sy++ {
		for sx := -coarseRadius; sx <= coarseRadius; sx++ {
			score := ncc(ref.quarter, src.quarter, sx, sy)
			if score > bestScore {
				bestScore = score
				bestX, bestY = sx, sy
			}
		}
	}

	// Refine at half resolution, always choosing the best half-res candidate.
	centerX, centerY := bestX*2, bestY*2
	bestScore = math.Inf(-1)
	const halfRadius = 4
	for sy := centerY - halfRadius; sy <= centerY+halfRadius; sy++ {
		for sx := centerX - halfRadius; sx <= centerX+halfRadius; sx++ {
			score := ncc(ref.half, src.half, sx, sy)
			if score > bestScore {
				bestScore = score
				bestX, bestY = sx, sy
			}
		}
	}

	// Refine at full resolution.
	centerX, centerY = bestX*2, bestY*2
	bestScore = math.Inf(-1)
	const fullRadius = 2
	for sy := centerY - fullRadius; sy <= centerY+fullRadius; sy++ {
		for sx := centerX - fullRadius; sx <= centerX+fullRadius; sx++ {
			score := ncc(ref.full, src.full, sx, sy)
			if score > bestScore {
				bestScore = score
				bestX, bestY = sx, sy
			}
		}
	}
	return bestX, bestY
}

func ncc(a, b *plane, sx, sy int) float64 {
	const margin = 4
	x0, x1 := margin, a.w-margin
	y0, y1 := margin, a.h-margin
	if x0 >= x1 || y0 >= y1 {
		return math.Inf(-1)
	}
	var sa, sb, saa, sbb, sab float64
	var n float64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			bx, by := x+sx, y+sy
			if bx < 0 || bx >= b.w || by < 0 || by >= b.h {
				continue
			}
			va := float64(a.pix[y*a.w+x])
			vb := float64(b.pix[by*b.w+bx])
			sa += va
			sb += vb
			saa += va * va
			sbb += vb * vb
			sab += va * vb
			n++
		}
	}
	if n < 64 {
		return math.Inf(-1)
	}
	cov := sab - sa*sb/n
	va := saa - sa*sa/n
	vb := sbb - sb*sb/n
	if va <= 1e-12 || vb <= 1e-12 {
		return math.Inf(-1)
	}
	return cov / math.Sqrt(va*vb)
}

func shiftRGB(src *rgbImage, sx, sy int) *rgbImage {
	out := &rgbImage{w: src.w, h: src.h, pix: make([]float32, src.w*src.h*3)}
	for y := 0; y < src.h; y++ {
		fy := float64(y + sy)
		if fy < 0 {
			fy = 0
		}
		if fy > float64(src.h-1) {
			fy = float64(src.h - 1)
		}
		y0 := int(math.Floor(fy))
		y1 := y0 + 1
		if y1 >= src.h {
			y1 = src.h - 1
		}
		wy := float32(fy - float64(y0))
		for x := 0; x < src.w; x++ {
			fx := float64(x + sx)
			if fx < 0 {
				fx = 0
			}
			if fx > float64(src.w-1) {
				fx = float64(src.w - 1)
			}
			x0 := int(math.Floor(fx))
			x1 := x0 + 1
			if x1 >= src.w {
				x1 = src.w - 1
			}
			wx := float32(fx - float64(x0))
			di := (y*src.w + x) * 3
			a := (y0*src.w + x0) * 3
			b := (y0*src.w + x1) * 3
			c := (y1*src.w + x0) * 3
			d := (y1*src.w + x1) * 3
			for ch := 0; ch < 3; ch++ {
				top := src.pix[a+ch]*(1-wx) + src.pix[b+ch]*wx
				bot := src.pix[c+ch]*(1-wx) + src.pix[d+ch]*wx
				out.pix[di+ch] = top*(1-wy) + bot*wy
			}
		}
	}
	return out
}

func fusionWeights(rgb *rgbImage) *plane {
	w, h := rgb.w, rgb.h
	gray := rgbGray(rgb)
	weights := make([]float32, w*h)
	at := func(x, y int) float32 {
		if x < 0 {
			x = 0
		}
		if x >= w {
			x = w - 1
		}
		if y < 0 {
			y = 0
		}
		if y >= h {
			y = h - 1
		}
		return gray.pix[y*w+x]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			g := gray.pix[i]
			contrast := float32(math.Abs(float64(4*g - at(x-1, y) - at(x+1, y) - at(x, y-1) - at(x, y+1))))
			r, gg, b := rgb.pix[i*3], rgb.pix[i*3+1], rgb.pix[i*3+2]
			dr, dg, db := r-gg, gg-b, b-r
			saturation := float32(math.Sqrt(float64((dr*dr + dg*dg + db*db) / 3)))
			well := float32(math.Exp(-float64((r-0.5)*(r-0.5)+(gg-0.5)*(gg-0.5)+(b-0.5)*(b-0.5)) / (2 * fusionSigma * fusionSigma)))
			weight := float32(math.Pow(float64(contrast+1e-4), 0.8) * math.Pow(float64(saturation+1e-4), 0.5) * math.Pow(float64(well+1e-6), 1.2))
			weights[i] = weight
		}
	}
	return &plane{w: w, h: h, ch: 1, pix: weights}
}

func pyramidLevels(w, h int) int {
	levels := 1
	for (w>>levels) > 8 && (h>>levels) > 8 && levels < 9 {
		levels++
	}
	return levels
}

func blur5(in *plane) *plane {
	k := [5]float32{1.0 / 16, 4.0 / 16, 6.0 / 16, 4.0 / 16, 1.0 / 16}
	w, h, ch := in.w, in.h, in.ch
	tmp := newPlane(w, h, ch)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for c := 0; c < ch; c++ {
				var acc float32
				for t := -2; t <= 2; t++ {
					xx := x + t
					if xx < 0 {
						xx = 0
					}
					if xx >= w {
						xx = w - 1
					}
					acc += k[t+2] * in.pix[(y*w+xx)*ch+c]
				}
				tmp.pix[(y*w+x)*ch+c] = acc
			}
		}
	}
	out := newPlane(w, h, ch)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for c := 0; c < ch; c++ {
				var acc float32
				for t := -2; t <= 2; t++ {
					yy := y + t
					if yy < 0 {
						yy = 0
					}
					if yy >= h {
						yy = h - 1
					}
					acc += k[t+2] * tmp.pix[(yy*w+x)*ch+c]
				}
				out.pix[(y*w+x)*ch+c] = acc
			}
		}
	}
	return out
}

func downsamplePlane(in *plane) *plane {
	blurred := blur5(in)
	nw := (in.w + 1) / 2
	nh := (in.h + 1) / 2
	out := newPlane(nw, nh, in.ch)
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			for c := 0; c < in.ch; c++ {
				out.pix[(y*nw+x)*in.ch+c] = blurred.pix[((2*y)*in.w+2*x)*in.ch+c]
			}
		}
	}
	return out
}

func upsampleTo(src, dst *plane) {
	sw, sh, dw, dh := src.w, src.h, dst.w, dst.h
	ch := src.ch
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(dh) - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(sh-1) {
			sy = float64(sh - 1)
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := float32(sy - float64(y0))
		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dw) - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(sw-1) {
				sx = float64(sw - 1)
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := float32(sx - float64(x0))
			di := (y*dw + x) * ch
			a := (y0*sw + x0) * ch
			b := (y0*sw + x1) * ch
			c := (y1*sw + x0) * ch
			d := (y1*sw + x1) * ch
			for k := 0; k < ch; k++ {
				top := src.pix[a+k]*(1-wx) + src.pix[b+k]*wx
				bot := src.pix[c+k]*(1-wx) + src.pix[d+k]*wx
				dst.pix[di+k] = top*(1-wy) + bot*wy
			}
		}
	}
}

func laplacianPyramid(img *plane, levels int) []*plane {
	gauss := make([]*plane, levels)
	gauss[0] = copyPlane(img)
	for l := 1; l < levels; l++ {
		gauss[l] = downsamplePlane(gauss[l-1])
	}
	lap := make([]*plane, levels)
	for l := 0; l < levels-1; l++ {
		up := newPlane(gauss[l].w, gauss[l].h, 3)
		upsampleTo(gauss[l+1], up)
		lap[l] = newPlane(gauss[l].w, gauss[l].h, 3)
		for i := range lap[l].pix {
			lap[l].pix[i] = gauss[l].pix[i] - up.pix[i]
		}
	}
	lap[levels-1] = copyPlane(gauss[levels-1])
	return lap
}

func gaussianPyramid(img *plane, levels int) []*plane {
	gauss := make([]*plane, levels)
	gauss[0] = copyPlane(img)
	for l := 1; l < levels; l++ {
		gauss[l] = downsamplePlane(gauss[l-1])
	}
	return gauss
}

func copyPlane(in *plane) *plane {
	out := newPlane(in.w, in.h, in.ch)
	copy(out.pix, in.pix)
	return out
}

func planeToImage(p *plane) stdimage.Image {
	img := stdimage.NewRGBA(stdimage.Rect(0, 0, p.w, p.h))
	for i := 0; i < p.w*p.h; i++ {
		for c := 0; c < 3; c++ {
			v := p.pix[i*3+c]
			if v < 0 {
				v = 0
			}
			if v > 1 {
				v = 1
			}
			img.Pix[i*4+c] = uint8(v*255 + 0.5)
		}
		img.Pix[i*4+3] = 255
	}
	return img
}
