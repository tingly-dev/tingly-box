package infer

import "math"

type kvCache struct {
	keys, values [layers][window][kvDim]float32
}

func dot(a, b []float32) float32 {
	var sum float32
	for i, x := range a {
		sum += x * b[i]
	}
	return sum
}

func matvec(dst, weights, x []float32) {
	for i := range dst {
		dst[i] = dot(x, weights[i*len(x):])
	}
}

func rms(dst, x, w []float32) {
	scale := float32(1 / math.Sqrt(float64(dot(x, x)/dim+1e-5)))
	for i, v := range x {
		dst[i] = v * scale * w[i]
	}
}

func rotate(x []float32, pos int) {
	for i := 0; i < len(x); i += 2 {
		angle := float64(pos) / math.Pow(10000, float64(i%headSize)/headSize)
		s, c := math.Sincos(angle)
		a, b := x[i], x[i+1]
		x[i], x[i+1] = a*float32(c)-b*float32(s), a*float32(s)+b*float32(c)
	}
}

func (cache *kvCache) attention(dst, q []float32, l, pos int) {
	var scores [window]float32
	for h := range heads {
		// Each pair of query heads shares one KV head.
		offset := h / (heads / kvHeads) * headSize
		query := q[h*headSize : (h+1)*headSize]
		peak := float32(math.Inf(-1))
		for t := 0; t <= pos; t++ {
			scores[t] = dot(query, cache.keys[l][t][offset:]) / float32(math.Sqrt(headSize))
			peak = max(peak, scores[t])
		}
		var sum float32
		for t := 0; t <= pos; t++ {
			scores[t] = float32(math.Exp(float64(scores[t] - peak)))
			sum += scores[t]
		}
		head := dst[h*headSize : (h+1)*headSize]
		clear(head)
		for t := 0; t <= pos; t++ {
			for i := range head {
				head[i] += scores[t] / sum * cache.values[l][t][offset+i]
			}
		}
	}
}

func (m *Model) forward(cache *kvCache, id, pos int) [dim]float32 {
	var x, norm, q, att, tmp [dim]float32
	var gate, up [hidden]float32
	copy(x[:], m.embedding[id*dim:])
	for l := range layers {
		rms(norm[:], x[:], m.attNorm[l*dim:])
		k, v := cache.keys[l][pos][:], cache.values[l][pos][:]
		matvec(q[:], m.q[l*dim*dim:], norm[:])
		matvec(k, m.k[l*kvDim*dim:], norm[:])
		matvec(v, m.v[l*kvDim*dim:], norm[:])
		rotate(q[:], pos)
		rotate(k, pos)
		cache.attention(att[:], q[:], l, pos)
		matvec(tmp[:], m.out[l*dim*dim:], att[:])
		for i := range x {
			x[i] += tmp[i]
		}

		rms(norm[:], x[:], m.ffNorm[l*dim:])
		matvec(gate[:], m.gate[l*hidden*dim:], norm[:])
		matvec(up[:], m.up[l*hidden*dim:], norm[:])
		for i, g := range gate {
			gate[i] = g / (1 + float32(math.Exp(-float64(g)))) * up[i]
		}
		matvec(tmp[:], m.down[l*dim*hidden:], gate[:])
		for i := range x {
			x[i] += tmp[i]
		}
	}
	rms(x[:], x[:], m.final)
	return x
}
