import balloon from './balloon.gif?inline'
import coast from './coast.svg?raw'
import inspiration from '../../features/image/components/inspiration.webp'

// Mirror the gateway's inline byte response. URL placeholders don't exercise
// the GIF decoder or SVG editor, which both need the original file.
export async function sampleImages(format: unknown, prompt: string, count: number) {
    if (format === 'gif') return [{ b64_json: balloon.split(',')[1] }]
    if (format === 'svg') {
        const colors = ['#F56640', '#E3A023', '#ED7690', '#9584D5']
        return Array.from({ length: count }, (_, i) => {
            const source = coast.replace('#F56640', colors[i % colors.length])
            return { b64_json: btoa(String.fromCharCode(...new TextEncoder().encode(source))) }
        })
    }

    // Use the matching quadrant for the four homepage examples. Keep the
    // existing diagnostic mocks for arbitrary prompts and grid requests.
    const first = [/浮世绘|woodblock print/i, /短发成年女性|film portrait/i,
        /香水瓶|studio still life/i, /小精灵|fluffy white/i].findIndex(pattern => pattern.test(prompt))
    if (first < 0 || /grid/i.test(prompt) || typeof Image === 'undefined') return
    const sheet = new Image()
    sheet.src = inspiration
    await sheet.decode()
    const canvas = document.createElement('canvas')
    canvas.width = 556
    canvas.height = 696
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    return Array.from({ length: count }, (_, i) => {
        const index = (first + i) % 4
        ctx.drawImage(sheet, -(index % 2) * (sheet.width - canvas.width),
            -Math.floor(index / 2) * (sheet.height - canvas.height))
        return { b64_json: canvas.toDataURL('image/webp', 0.94).split(',')[1] }
    })
}
