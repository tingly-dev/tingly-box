// Provider probes (/api/v2/probe).
import { HttpResponse, type RequestHandler, http } from 'msw'
import { getMockProviders } from './providerFixtures'

// Counter for alternating probe responses
let probeRequestCount = 0

export const probeHandlers: RequestHandler[] = [
    // Probe V2 (E2E) — used by the quick test button and the Probe dialog.
    // Alternates success/failure so both pill states are previewable.
    http.post('/api/v2/probe', async ({ request }) => {
        const body = await request.json() as any
        const provider = body?.target_type === 'provider'
            ? getMockProviders().find((item) => item.uuid === body.provider_uuid)
            : undefined
        const protocol = body?.protocol || (provider?.api_style === 'anthropic' ? 'anthropic_v1' : 'openai_chat')
        const requestPath = protocol === 'anthropic_v1'
            ? '/tingly/anthropic/v1/messages'
            : protocol === 'openai_responses' ? '/tingly/openai/responses' : '/tingly/openai/chat/completions'
        const upstreamApi = provider?.api_style === 'anthropic' ? 'anthropic_v1' : 'openai_chat'
        const upstreamPath = upstreamApi === 'anthropic_v1' ? '/messages' : '/chat/completions'
        const upstreamBase = provider?.api_base_openai || provider?.api_base_anthropic || provider?.api_base
        probeRequestCount++
        const isSuccess = probeRequestCount % 3 !== 0
        await new Promise((r) => setTimeout(r, 800))

        if (!isSuccess) {
            return HttpResponse.json({
                success: false,
                error: {
                    message: 'Simulated upstream error: connection timeout',
                    type: 'probe_error',
                },
            })
        }

        const isStream = body?.stream ?? true
        const content = isStream
            ? JSON.stringify([{ choices: [{ delta: { content: 'Hello! Mock streaming probe response.' } }] }])
            : JSON.stringify({ choices: [{ message: { content: 'Hello! Mock nonstream probe response.' } }] })

        return HttpResponse.json({
            success: true,
            data: {
                content,
                latency_ms: Math.floor(Math.random() * 2200) + 400,
                request_url: `http://localhost:12222${requestPath}`,
                stream: isStream,
                usage: {
                    input_tokens: 21,
                    output_tokens: 14,
                    cache_read_tokens: 0,
                },
                selected_provider: provider?.name || 'Anthropic',
                selected_provider_uuid: provider?.uuid,
                selected_model: provider ? body.model : 'claude-opus-4-8',
                routing_source: provider ? (body.direct ? undefined : 'probe_pin') : 'load_balancer',
                upstream_api: provider ? upstreamApi : 'anthropic_v1',
                upstream_url: provider && upstreamBase
                    ? `${upstreamBase.replace(/\/$/, '')}${upstreamPath}`
                    : 'https://api.anthropic.com/v1/messages',
                matched_rule_desc: provider ? undefined : 'Route gpt-5.6-sol to Anthropic claude-opus-4-8',
                applied_flags: '',
            },
        })
    }),
    // Probe cURL — mirrors the request config so the cURL section previews.
    http.post('/api/v2/probe/curl', async ({ request }) => {
        const body = await request.json() as any
        const isStream = body?.stream ?? false
        const protocol = body?.protocol || 'openai_chat'
        const throughTB = !body?.direct
        const url =
            protocol === 'anthropic_v1'
                ? 'http://localhost:12222/tingly/anthropic/v1/messages'
                : protocol === 'openai_responses'
                  ? 'http://localhost:12222/tingly/openai/responses'
                  : 'http://localhost:12222/tingly/openai/chat/completions'
        const headers: Record<string, string> =
            protocol === 'anthropic_v1'
                ? { 'Content-Type': 'application/json', 'x-api-key': '$TB_API_KEY', 'anthropic-version': '2023-06-01' }
                : { 'Content-Type': 'application/json', Authorization: 'Bearer $TB_API_KEY' }
        const baseHeaders = throughTB
            ? headers
            : Object.fromEntries(Object.entries(headers).map(([k, v]) => [k, v.replace('$TB_API_KEY', '$UPSTREAM_API_KEY')]))
        // Bench's header overrides (name -> value, '' = remove) must show up
        // here — the real backend applies them before the curl is built too
        // (.design/bench.md §7), so the mock has to match or the payload
        // panel lies about what a header override actually does.
        const headersOut = { ...baseHeaders } as Record<string, string>
        for (const [name, value] of Object.entries((body?.headers ?? {}) as Record<string, string>)) {
            const existingKey = Object.keys(headersOut).find((k) => k.toLowerCase() === name.toLowerCase())
            if (value === '') {
                if (existingKey) delete headersOut[existingKey]
            } else if (existingKey) {
                headersOut[existingKey] = value
            } else {
                headersOut[name] = value
            }
        }
        const visionDataURL = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAQAAAAEACAIAAADTED8xAAAB+0lEQVR42u3TQQkAAAjAwPUvrX8reHAJBmsK3pIAA4ABwABgADAAGAAMAAYAA4ABwABgADAAGAAMAAYAA4ABwABgADAAGAAMAAYAA4ABwABgADAAGAAMAAYAA4ABwABgADAAGAAMAAYAA4ABwABgADAAGAAMAAYAA4ABwAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgAJMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAyAASTAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAYAAwABgADgAHAAGAAMAAGAAOAAcAAYAAwABgADAAGAAOAAcAAYAAwABgADAAGAAOAAcAAYAAwABgADAAGAAOAAcAAYAAwABgADAAGAAOAAcAAYAAwABgADAAGAAOAAcAAYAAwABgADADHAllMDvLkz2XNAAAAAElFTkSuQmCC'
        const messages =
            body?.vision === 'user'
                ? [{ role: 'user', content: [{ type: 'text', text: 'What color is this image? Answer with one word.' }, { type: 'image_url', image_url: { url: visionDataURL } }] }]
                : body?.vision === 'tool'
                  ? [
                        { role: 'user', content: 'Analyze the image using the capture tool.' },
                        { role: 'assistant', content: '', tool_calls: [{ id: 'call_vision_1', type: 'function', function: { name: 'vision_capture', arguments: '{}' } }] },
                        { role: 'tool', tool_call_id: 'call_vision_1', content: [{ type: 'text', text: 'Image captured.' }, { type: 'image_url', image_url: { url: visionDataURL } }] },
                    ]
                  : [{ role: 'user', content: body?.message || 'Hello, this is a test message.' }]
        const mockBody = JSON.stringify({ model: body?.model || 'mock-model', stream: isStream, messages }, null, 2)
        const headerArgs = Object.entries(headersOut).map(([k, v]) => `  -H '${k}: ${v}'`).join(' \\\n')
        const command = `curl${isStream ? ' -N' : ''} \\\n${headerArgs} \\\n  -d '${mockBody}' \\\n  ${url}`
        return HttpResponse.json({
            success: true,
            data: {
                command,
                method: 'POST',
                url,
                headers: headersOut,
                body: mockBody,
                key_env_var: throughTB ? '$TB_API_KEY' : '$UPSTREAM_API_KEY',
            },
        })
    }),
]
