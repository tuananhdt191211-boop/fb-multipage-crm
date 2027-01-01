import type { VideoPart } from './videoStudio'

export function layout(parts: VideoPart[]) {
  let frame = 0
  return parts.map((part, index) => {
    const from = frame
    frame += Math.round(30 * (part.end - part.start) / part.speed)
    return { part, index, from, to: frame, frames: frame - from }
  })
}

export function splitPoint(p: VideoPart, offset: number) {
  const time = Math.round((p.start + offset / 30 * p.speed) * 1000) / 1000
  return time - p.start >= .3 - 1e-8 && p.end - time >= .3 - 1e-8 ? time : null
}

export function timecode(frames: number) {
  const f = Math.max(0, Math.floor(frames))
  return [Math.floor(f/1800), Math.floor(f/30)%60, f%30].map(n=>String(n).padStart(2,'0')).join(':')
}

function srtTime(frame:number) {
  return new Date(Math.round(frame * 1000 / 30)).toISOString().slice(11,23).replace('.', ',')
}

export function subtitles(parts: VideoPart[]) {
  return layout(parts).filter(c=>c.part.text.trim()).map(({part,from,to},i)=>
    [i+1,srtTime(from)+' --> '+srtTime(to),part.text.trim().replace(/\n\s*\n/g,'\n')].join('\r\n')
  ).join('\r\n\r\n')+'\r\n'
}
