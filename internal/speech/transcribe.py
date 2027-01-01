"""Transcribe an audio file with faster-whisper, on this computer.

Reads a JSON config path from argv[1]: {"audio", "model", "models_dir",
"language"}, and for a part of a long recording "start" and "length" in
seconds. Prints one JSON object: {"language", "duration", "text",
"segments": [{"start", "end", "text"}]}. With "length", "next" is where the
following part starts, left out after the last one; times are always from
the recording's start, and "duration" is all of it. With "words", each
segment has "words", a list like "segments" whose texts keep the space before
them.
"""
import json
import sys

from faster_whisper import WhisperModel

RATE = 16000


def part(audio, start, length):
    """The samples of one part, and where the next starts (None at the end).

    A part ends in the quietest fifth of a second of its last 20 seconds, so
    a word isn't cut in two.
    """
    import numpy as np

    begin = min(int(start * RATE), len(audio))
    end = begin + int(length * RATE)
    # What would be left is too short to be worth a part of its own.
    if end + 30 * RATE >= len(audio):
        return audio[begin:], None
    step = RATE // 5
    back = min(20 * RATE, (end - begin) // 2)
    tail = audio[end - back:end]
    tail = tail[: len(tail) // step * step].reshape(-1, step)
    quiet = int(np.argmin(np.square(tail).mean(axis=1)))
    end = end - back + quiet * step + step // 2
    return audio[begin:end], end / RATE


cfg = json.load(open(sys.argv[1]))
audio, offset, following, total = cfg["audio"], 0.0, None, None
if cfg.get("length"):
    from faster_whisper.audio import decode_audio

    whole = decode_audio(audio, sampling_rate=RATE)
    offset, total = float(cfg.get("start") or 0), len(whole) / RATE
    audio, following = part(whole, offset, float(cfg["length"]))
    del whole
out, language = [], cfg.get("language") or ""
if not isinstance(audio, str) and len(audio) == 0:
    pass
else:
    model = WhisperModel(cfg["model"], device="cpu", compute_type="int8", download_root=cfg["models_dir"])
    more = {"word_timestamps": True} if cfg.get("words") else {}
    segments, info = model.transcribe(audio, language=cfg.get("language") or None, vad_filter=True, **more)
    for s in segments:
        segment = {"start": round(offset + s.start, 2), "end": round(offset + s.end, 2), "text": s.text.strip()}
        if more:
            segment["words"] = [{"start": round(offset + w.start, 2), "end": round(offset + w.end, 2), "text": w.word} for w in s.words or []]
        out.append(segment)
    language = info.language
    if total is None:
        total = info.duration
result = {
    "language": language,
    "duration": round(total or 0, 2),
    "text": " ".join(s["text"] for s in out).strip(),
    "segments": out,
}
if following is not None:
    result["next"] = round(following, 2)
json.dump(result, sys.stdout)
