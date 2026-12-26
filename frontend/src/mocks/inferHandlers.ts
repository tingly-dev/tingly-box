// Infer (local models) mock routes: the /api/v1/infer/... routes Model
// Select's Infer cards and the progress panel call (.design/infer-extension.md
// §0.2), so mock mode and ui-preview screenshots work. Installs progress in
// memory over a few seconds and stream their events like the server
// (`id:` + `data:` per event). One model starts installed, one mid-install is
// paused, one failed, one is too large for this mock computer.
import { HttpResponse, type RequestHandler, http } from 'msw'
import type { CatalogEntry, InferJob, InferJobEvent, LocateResult } from '@/features/infer/inferApi'

const MiB = 1024 ** 2
const GiB = 1024 ** 3

const entry = (name: string, title: string, bytes: number, ram: string, extra: Partial<CatalogEntry> = {}): CatalogEntry =>
    ({ name, title, license: 'Apache-2.0', hardware: 'cpu', total_bytes: Math.round(bytes), ram, min_ram_gib: 1, recommended_ram_gib: 2, ...extra })

const catalog: CatalogEntry[] = [
    entry('qwen2.5-0.5b', 'Qwen2.5 0.5B Instruct', 644 * MiB, 'ok', { installed: 'qwen2.5-0.5b' }),
    entry('smollm2-135m', 'SmolLM2 135M Instruct', 138 * MiB, 'ok'),
    entry('qwen3-0.6b', 'Qwen3 0.6B', 610 * MiB, 'ok'),
    entry('qwen3-4b', 'Qwen3 4B', 2.5 * GiB, 'ok', { recommended: true }),
    entry('qwen3-8b', 'Qwen3 8B', 5 * GiB, 'tight'),
    entry('gemma-3-4b', 'Gemma 3 4B', 2.5 * GiB, 'ok', { license: 'Gemma' }),
    entry('llama-3.2-3b', 'Llama 3.2 3B', 2 * GiB, 'ok', { license: 'Llama 3.2' }),
    entry('phi-4-mini', 'Phi-4 mini', 2.4 * GiB, 'ok', { license: 'MIT' }),
    entry('qwen2.5-vl-3b', 'Qwen2.5-VL 3B', 18.6 * GiB, 'insufficient', { hardware: 'vision' }),
    entry('mlx-qwen2.5-0.5b', 'Qwen2.5 0.5B Instruct (MLX 4-bit)', 278 * MiB, 'ok', { hardware: 'mlx', installed: 'mlx-qwen2.5-0.5b' }),
    entry('mlx-qwen3-0.6b', 'Qwen3 0.6B (MLX 4-bit)', 335 * MiB, 'ok', { hardware: 'mlx' }),
    entry('mlx-smollm2-135m', 'SmolLM2 135M Instruct (MLX 8-bit)', 145 * MiB, 'ok', { hardware: 'mlx' }),
]

// Custom model names this mock computer "has": an HF cache repo and a file.
const localModels: Record<string, Partial<LocateResult>> = {
    'Qwen/Qwen3-1.7B-GGUF': { source: 'hf_cache', path: '/home/me/.cache/huggingface/hub/models--Qwen--Qwen3-1.7B-GGUF/snapshots/abc/Qwen3-1.7B-Q8_0.gguf' },
    '/models/my-finetune.gguf': { source: 'file', path: '/models/my-finetune.gguf' },
    'mlx-community/Qwen3-1.7B-4bit': { source: 'hf_cache', path: '/home/me/.cache/huggingface/hub/models--mlx-community--Qwen3-1.7B-4bit/snapshots/abc' },
}

const locate = (model: string): LocateResult => {
    if (catalog.some((e) => e.name === model)) return { model, found: true, installed: false, source: 'catalog' }
    const hit = localModels[model]
    if (hit) return { model, found: true, installed: false, ...hit }
    return {
        model, found: false, installed: false,
        error: `no local model named "${model}"`,
        hint: 'Use an absolute .gguf path, a name under the Infer models folder, or org/repo[:file or quant] already in the Hugging Face cache.',
    }
}

interface MockJob { job: InferJob; events: InferJobEvent[]; timer?: ReturnType<typeof setInterval> }
const jobs = new Map<string, MockJob>()
let jobSeq = 0

// Tests shorten the step to run a whole install quickly.
export const inferMockTiming = { stepMs: 400 }
const STEPS = 15

const settled = (name: string, state: 'canceled' | 'failed', fraction: number, error?: InferJob['error']) => {
    const e = catalog.find((c) => c.name === name)!
    const id = `job-${++jobSeq}`
    const done = Math.round((e.total_bytes ?? 0) * fraction)
    jobs.set(id, {
        job: { id, name, model_id: name, state, bytes_done: done, bytes_total: e.total_bytes, started_at: new Date().toISOString(), ended_at: new Date().toISOString(), error },
        events: [],
    })
}
settled('llama-3.2-3b', 'canceled', 0.63)
settled('gemma-3-4b', 'failed', 0.2, { code: 'network', message: 'Could not reach Hugging Face', hint: 'Check the network, or set a Hugging Face mirror.' })

function startJob(e: CatalogEntry): InferJob {
    const id = `job-${++jobSeq}`
    const name = e.name ?? ''
    const total = e.total_bytes ?? 0
    const job: InferJob = { id, name, model_id: name, state: 'running', bytes_done: 0, bytes_total: total, started_at: new Date().toISOString() }
    const m: MockJob = { job, events: [] }
    jobs.set(id, m)
    e.job = id
    let step = 0
    m.timer = setInterval(() => {
        if (m.job.state !== 'running') { clearInterval(m.timer); return }
        step++
        const done = Math.min(total, Math.round(total * step / STEPS))
        const final = step >= STEPS
        m.job = { ...m.job, bytes_done: done, state: final ? 'succeeded' : 'running', ...(final ? { ended_at: new Date().toISOString() } : {}) }
        m.events.push({ seq: m.events.length + 1, stage: 'model', action: final ? 'fetched' : 'progress', file: `${name}.gguf`, done, total, bytes_done: done, bytes_total: total, state: m.job.state, final })
        if (final) {
            clearInterval(m.timer)
            e.installed = name
            e.job = undefined
        }
    }, inferMockTiming.stepMs)
    return job
}

const notFound = (what: string) => HttpResponse.json({ error: `${what} not found`, code: 'not_found' }, { status: 404 })

export const inferHandlers: RequestHandler[] = [
    http.get('/api/v1/infer/catalog', () => HttpResponse.json({ models: catalog })),
    http.get('/api/v1/infer/locate', ({ request }) =>
        HttpResponse.json(locate(new URL(request.url).searchParams.get('model') ?? ''))),
    http.post('/api/v1/infer/models/:id/install', ({ params }) => {
        const e = catalog.find((c) => c.name === params.id)
        if (!e) return notFound('model')
        const running = [...jobs.values()].find((m) => m.job.name === e.name && m.job.state === 'running')
        return HttpResponse.json(running?.job ?? startJob(e), { status: 202 })
    }),
    http.get('/api/v1/infer/jobs', () => HttpResponse.json({ jobs: [...jobs.values()].map((m) => m.job) })),
    http.get('/api/v1/infer/jobs/:id/events', ({ params, request }) => {
        const m = jobs.get(String(params.id))
        if (!m) return notFound('job')
        let sent = Number(new URL(request.url).searchParams.get('after') ?? 0)
        const enc = new TextEncoder()
        const frame = (ev: InferJobEvent) => enc.encode(`id: ${ev.seq}\ndata: ${JSON.stringify(ev)}\n\n`)
        const stream = new ReadableStream({
            start(controller) {
                const flush = () => {
                    for (const ev of m.events.slice(sent)) {
                        controller.enqueue(frame(ev))
                        sent = ev.seq ?? sent
                        if (ev.final) { controller.close(); return true }
                    }
                    if (m.job.state !== 'running') {
                        const ev: InferJobEvent = { seq: m.events.length + 1, bytes_done: m.job.bytes_done, bytes_total: m.job.bytes_total, state: m.job.state, final: true, error: m.job.error }
                        m.events.push(ev)
                        controller.enqueue(frame(ev))
                        controller.close()
                        return true
                    }
                    return false
                }
                if (flush()) return
                const timer = setInterval(() => { if (flush()) clearInterval(timer) }, inferMockTiming.stepMs / 2)
            },
        })
        return new HttpResponse(stream, { headers: { 'Content-Type': 'text/event-stream' } })
    }),
    http.get('/api/v1/infer/jobs/:id', ({ params }) => {
        const m = jobs.get(String(params.id))
        return m ? HttpResponse.json(m.job) : notFound('job')
    }),
    http.delete('/api/v1/infer/jobs/:id', ({ params }) => {
        const m = jobs.get(String(params.id))
        if (!m) return notFound('job')
        if (m.job.state === 'running') {
            m.job = { ...m.job, state: 'canceled', ended_at: new Date().toISOString(), error: { code: 'canceled', message: 'install paused' } }
            const e = catalog.find((c) => c.name === m.job.name)
            if (e) e.job = undefined
        }
        return HttpResponse.json(m.job)
    }),
]
