// Image generation and image-to-prompt through the gateway, and the imagegen scenario info.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { sampleImages } from './image/samples'

// Shared by the imagegen fixtures below: SVG source -> data URL.
const svgDataUrl = (svg: string): string =>
    `data:image/svg+xml;base64,${btoa(unescape(encodeURIComponent(svg)))}`

export const imageHandlers: RequestHandler[] = [
    // Read-only imagegen scenario info — shown, never opened, by the Image
    // Playground header (see features/image/ImagePlaygroundPage + ImageGenPlaygroundCard).
    http.get('/api/v1/imagegen/info', () => {
        return HttpResponse.json({ success: true, output_dir: '/home/demo/.tingly-box/image' })
    }),
    // Image to Prompt: answers in the shape the instructions ask for, so the
    // starters can be told apart against the mock backend.
    // Idea to Prompt shares the scenario: a text-only user turn is a
    // description to expand.
    http.post('*/tingly/imageprompt/v1/chat/completions', async ({ request }) => {
        const body = (await request.json()) as any
        const system = String(body?.messages?.find((m: any) => m.role === 'system')?.content ?? '')
        const user = body?.messages?.find((m: any) => m.role === 'user')?.content
        await new Promise((r) => setTimeout(r, 900))
        // A description that is not English gets a canned English subject, so
        // the answer reads like a real expansion in the screenshots.
        const described = typeof user === 'string' ? user.replace(/^Description:\s*/, '') : null
        const idea = described !== null && /[^\p{ASCII}]/u.test(described)
            ? 'a girl holding a red umbrella in a neon-lit alley on a rainy night'
            : described
        const content = idea !== null
            ? /comma-separated list of tags/i.test(system)
                ? `digital illustration, ${idea}, centered composition, soft rim light, muted teal and amber palette, fine grain, detailed background`
                : /light touch/i.test(system)
                    ? `${idea}, digital illustration, medium shot, soft evening light, muted palette`
                    : `Digital illustration of ${idea}, shown as a medium-wide shot from eye level with a gentle depth of field. The setting is quiet and uncluttered so the subject reads first; soft evening light comes from the left and leaves a warm rim along its edges. A muted palette of teal, slate and amber, fine paper grain, calm editorial mood.`
            : /comma-separated list of tags/i.test(system)
            ? 'flat illustration, young woman, short black hair, cream sweater, head and shoulders, centered, night, rain, convenience store, warm window light, navy and beige palette, clean shapes, editorial poster'
            : /only how it is made/i.test(system)
                ? 'flat vector illustration, no outlines, soft geometric shapes, muted navy and warm beige palette, gentle rim light, centered composition, generous negative space, quiet editorial poster style'
                : 'Flat vector illustration of a young woman with short black hair and a cream sweater, head-and-shoulders portrait, centered, straight-on eye-level view. A rainy night street behind her, warm light from a shop window on her face, muted palette of navy, warm beige and charcoal, clean shapes with no outlines, quiet editorial poster style.'
        return HttpResponse.json({
            id: `chatcmpl-mock-${Date.now()}`,
            object: 'chat.completion',
            created: Math.floor(Date.now() / 1000),
            model: body?.model ?? 'claude-sonnet-5',
            choices: [{ index: 0, finish_reason: 'stop', message: { role: 'assistant', content } }],
        })
    }),
    http.post('*/tingly/imagegen/v1/images/generations', async ({ request }) => {
        const body = (await request.json()) as any
        const n = Math.max(1, Math.min(10, Number(body?.n) || 1))
        const size = typeof body?.size === 'string' ? body.size : '1024x1024'
        const [w, h] = size.split('x').map(Number)
        const palette = ['#7c3aed', '#06b6d4', '#10b981', '#f59e0b', '#ef4444', '#3b82f6']
        const promptText = String(body?.prompt ?? '').slice(0, 80).replace(/[<>&"]/g, '')

        // A prompt carrying `[fail]` gets the upstream error a real provider
        // would return, so the playground's failed-run card is exercisable
        // against the mock backend too.
        if (/\[fail\]/i.test(promptText)) {
            await new Promise((r) => setTimeout(r, 300))
            return HttpResponse.json(
                { error: { message: 'mock upstream rejected the request (prompt contains [fail])', type: 'server_error' } },
                { status: 502 },
            )
        }

        // A prompt carrying `[slow]` answers after 30s, so the pending card's
        // Cancel button is exercisable against the mock backend too.
        if (/\[slow\]/i.test(promptText)) {
            await new Promise((r) => setTimeout(r, 30_000))
        }

        // A prompt that asks for an NxM grid gets a real grid back, so the
        // playground's slicer is exercisable against the mock backend.
        const sheet = /(\d+)\s*[x×]\s*(\d+)\s+grid/i.exec(promptText)

        // A prompt naming one of the fake backgrounds gets that background
        // painted behind the sheet, so the playground's background cleanup is
        // exercisable against the mock backend too.
        const fakeBackground = /checkerboard|checker|transparent/i.test(promptText)
            ? 'checker'
            : /green\s*screen|greenscreen/i.test(promptText) ? 'green' : 'none'

        const backgroundMarkup = (): string => {
            if (fakeBackground === 'green') return '<rect width="100%" height="100%" fill="#00b140"/>'
            if (fakeBackground === 'checker') {
                return '<defs><pattern id="tb-checker" width="48" height="48" patternUnits="userSpaceOnUse">'
                    + '<rect width="48" height="48" fill="#ffffff"/>'
                    + '<rect width="24" height="24" fill="#cccccc"/>'
                    + '<rect x="24" y="24" width="24" height="24" fill="#cccccc"/>'
                    + '</pattern></defs><rect width="100%" height="100%" fill="url(#tb-checker)"/>'
            }
            return ''
        }

        const makeSheetSvgDataUrl = (cols: number, rows: number, offset: number): string => {
            const cellW = w / cols
            const cellH = h / rows
            const radius = Math.min(cellW, cellH) * 0.36
            let body = backgroundMarkup()
            for (let row = 0; row < rows; row += 1) {
                for (let col = 0; col < cols; col += 1) {
                    const idx = row * cols + col
                    const cx = cellW * (col + 0.5)
                    const cy = cellH * (row + 0.5)
                    body += `<circle cx="${cx}" cy="${cy}" r="${radius}" fill="${palette[(idx + offset) % palette.length]}" stroke="white" stroke-width="${radius * 0.16}"/>`
                        + `<text x="${cx}" y="${cy + radius * 0.2}" font-family="sans-serif" font-size="${radius * 0.7}" fill="white" text-anchor="middle" font-weight="700">${idx + 1}</text>`
                }
            }
            return svgDataUrl(`<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">${body}</svg>`)
        }

        const makeSvgDataUrl = (idx: number): string => {
            if (sheet) return makeSheetSvgDataUrl(Number(sheet[1]), Number(sheet[2]), idx)
            const bg = palette[idx % palette.length]
            const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">`
                + `<rect width="100%" height="100%" fill="${bg}"/>`
                + `<text x="50%" y="45%" font-family="sans-serif" font-size="${Math.round(w / 18)}" fill="white" text-anchor="middle" font-weight="700">MOCK #${idx + 1}</text>`
                + `<text x="50%" y="56%" font-family="sans-serif" font-size="${Math.round(w / 36)}" fill="white" fill-opacity="0.85" text-anchor="middle">${promptText}</text>`
                + `<text x="50%" y="95%" font-family="monospace" font-size="${Math.round(w / 50)}" fill="white" fill-opacity="0.7" text-anchor="middle">${body?.model ?? ''} · ${size} · q=${body?.quality ?? 'auto'}</text>`
                + `</svg>`
            return svgDataUrl(svg)
        }

        // Simulate a small latency so the loading state is visible
        await new Promise((r) => setTimeout(r, 600))

        // A prompt carrying `[partial]` gets back half of what it asked for
        // (rounded up), the way a provider that caps n — or a Codex fan-out
        // with a failed call — does, so the card's missing slots are
        // exercisable too.
        const returned = /\[partial\]/i.test(promptText) ? Math.ceil(n / 2) : n

        return HttpResponse.json({
            created: Math.floor(Date.now() / 1000),
            data: await sampleImages(body?.output_format, promptText, returned) ?? Array.from({ length: returned }, (_, i) => ({ url: makeSvgDataUrl(i) })),
        })
    }),
    // Mirrors the generations mock above but reads the standard OpenAI
    // multipart /images/edits wire format (the openai SDK's images.edit()
    // always multipart-encodes, regardless of upstream vendor).
    http.post('*/tingly/imagegen/v1/images/edits', async ({ request }) => {
        const form = await request.formData()
        const n = Math.max(1, Math.min(10, Number(form.get('n')) || 1))
        const sizeValue = form.get('size')
        const size = typeof sizeValue === 'string' && sizeValue ? sizeValue : '1024x1024'
        const [w, h] = size.split('x').map(Number)
        const palette = ['#7c3aed', '#06b6d4', '#10b981', '#f59e0b', '#ef4444', '#3b82f6']
        const promptText = String(form.get('prompt') ?? '').slice(0, 80).replace(/[<>&"]/g, '')
        const model = form.get('model') ?? ''
        const quality = form.get('quality') || 'auto'

        const makeSvgDataUrl = (idx: number): string => {
            const bg = palette[(idx + 2) % palette.length]
            const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">`
                + `<rect width="100%" height="100%" fill="${bg}"/>`
                + `<text x="50%" y="45%" font-family="sans-serif" font-size="${Math.round(w / 18)}" fill="white" text-anchor="middle" font-weight="700">EDITED #${idx + 1}</text>`
                + `<text x="50%" y="56%" font-family="sans-serif" font-size="${Math.round(w / 36)}" fill="white" fill-opacity="0.85" text-anchor="middle">${promptText}</text>`
                + `<text x="50%" y="95%" font-family="monospace" font-size="${Math.round(w / 50)}" fill="white" fill-opacity="0.7" text-anchor="middle">${model} · ${size} · q=${quality}</text>`
                + `</svg>`
            return svgDataUrl(svg)
        }

        // Same `[fail]` escape hatch the generations mock has, so a failed
        // *edit* — the one whose card has to keep showing its source images —
        // is exercisable too.
        if (/\[fail\]/i.test(promptText)) {
            await new Promise((r) => setTimeout(r, 300))
            return HttpResponse.json(
                { error: { message: 'mock upstream rejected the request (prompt contains [fail])', type: 'server_error' } },
                { status: 502 },
            )
        }

        // Simulate a small latency so the loading state is visible
        await new Promise((r) => setTimeout(r, 600))

        return HttpResponse.json({
            created: Math.floor(Date.now() / 1000),
            data: await sampleImages(form.get('output_format'), promptText, n) ?? Array.from({ length: n }, (_, i) => ({ url: makeSvgDataUrl(i) })),
        })
    }),
]
