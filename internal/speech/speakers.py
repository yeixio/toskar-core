"""Find who speaks when in a recording, on this computer.

Reads a JSON config path from argv[1]: {"audio", "segmentation",
"embedding", "threads", "threshold"}. Prints {"turns": [{"start", "end",
"speaker"}]}, in order of time, with speakers numbered from 1 in the order
they're first heard. Nobody is recognized: voices are only told apart
within the one recording.
"""
import json
import sys

import av
import numpy as np
import sherpa_onnx

RATE = 16000
# One person's voice comes out of the first pass as several, since they turn
# their head or move. Two voices at least this alike, by the cosine of what
# all their turns sound like, are one person. On recorded meetings the same
# person was 0.7 to 0.97 alike, and two people 0.69 at most.
SAME = 0.72
# A voice heard for less than this many seconds in all, or this share of a
# short recording, isn't one more person: it's whoever it's most like, or a
# cough, a laugh, or a noise when that's less than LIKE.
LEAST, LEAST_SHARE, LIKE = 45.0, 0.05, 0.4

def decode(path):
    resampler = av.AudioResampler(format="s16", layout="mono", rate=RATE)
    chunks = []
    with av.open(path, metadata_errors="ignore") as file:
        for frame in file.decode(audio=0):
            chunks += [f.to_ndarray()[0] for f in resampler.resample(frame)]
    chunks += [f.to_ndarray()[0] for f in resampler.resample(None)]
    if not chunks:
        return np.zeros(0, dtype=np.float32)
    return np.concatenate(chunks).astype(np.float32) / 32768


def find(audio, cfg):
    threads = int(cfg.get("threads") or 1)
    config = sherpa_onnx.OfflineSpeakerDiarizationConfig(
        segmentation=sherpa_onnx.OfflineSpeakerSegmentationModelConfig(
            pyannote=sherpa_onnx.OfflineSpeakerSegmentationPyannoteModelConfig(model=cfg["segmentation"]),
            num_threads=threads,
        ),
        embedding=sherpa_onnx.SpeakerEmbeddingExtractorConfig(model=cfg["embedding"], num_threads=threads),
        clustering=sherpa_onnx.FastClusteringConfig(num_clusters=-1, threshold=float(cfg["threshold"])),
        min_duration_on=0.3,
        min_duration_off=0.5,
    )
    if not config.validate():
        raise SystemExit("the speaker models can't be read")
    found = sherpa_onnx.OfflineSpeakerDiarization(config).process(audio).sort_by_start_time()
    return [(s.start, s.end, s.speaker) for s in found]


def sound(audio, found, cfg):
    """What each voice sounds like, from its longest turns, and its seconds."""
    extractor = sherpa_onnx.SpeakerEmbeddingExtractor(
        sherpa_onnx.SpeakerEmbeddingExtractorConfig(model=cfg["embedding"], num_threads=int(cfg.get("threads") or 1))
    )
    turns, voices = {}, {}
    for start, end, who in found:
        turns.setdefault(who, []).append((end - start, start))
    for who, theirs in turns.items():
        total = 0
        for length, start in sorted(theirs, reverse=True)[:20]:
            length = min(length, 10)
            stream = extractor.create_stream()
            stream.accept_waveform(RATE, audio[int(start * RATE) : int((start + length) * RATE)])
            stream.input_finished()
            if not extractor.is_ready(stream):
                continue
            vector = np.array(extractor.compute(stream))
            total = total + vector / (np.linalg.norm(vector) or 1) * length
        voices[who] = (total, sum(length for length, _ in theirs))
    return voices


def join(voices):
    """Which person each voice is: the same number for one person, and None
    for a noise."""
    people = {who: [vector, seconds, [who]] for who, (vector, seconds) in voices.items() if np.any(vector)}
    least = min(LEAST, LEAST_SHARE * sum(seconds for _, seconds in voices.values()))

    def alike(a, b):
        a, b = people[a][0], people[b][0]
        return float(a @ b / (np.linalg.norm(a) * np.linalg.norm(b)))

    def one(a, b):
        gone = people.pop(b)
        people[a] = [people[a][0] + gone[0], people[a][1] + gone[1], people[a][2] + gone[2]]

    while len(people) > 1:
        most, a, b = max((alike(a, b), a, b) for a in people for b in people if a < b)
        if most < SAME:
            break
        one(a, b)
    for who in sorted(people, key=lambda w: people[w][1]):
        if people[who][1] >= least or len(people) == 1:
            continue
        most, other = max((alike(who, o), o) for o in people if o != who)
        if most >= LIKE:
            one(other, who)
        else:
            del people[who]
    return {voice: person for person, (_, _, theirs) in people.items() for voice in theirs}


def tidy(found, person):
    numbers, turns = {}, []
    for start, end, who in found:
        if person.get(who) is None:
            continue
        number = numbers.setdefault(person[who], len(numbers) + 1)
        last = turns[-1] if turns else None
        if last and last["speaker"] == number and start - last["end"] < 0.5:
            last["end"] = round(max(last["end"], end), 2)
            continue
        turns.append({"start": round(start, 2), "end": round(end, 2), "speaker": number})
    return turns


if __name__ == "__main__":
    cfg = json.load(open(sys.argv[1]))
    audio = decode(cfg["audio"])
    found = find(audio, cfg) if len(audio) >= RATE else []
    json.dump({"turns": tidy(found, join(sound(audio, found, cfg)))}, sys.stdout)
