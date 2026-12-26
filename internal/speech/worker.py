"""Live voice mode's speech worker (toskar-core#795): Whisper and Piper kept
loaded between turns, so a turn doesn't wait for Python and the models to
start.

Reads one JSON request per line on stdin and writes one JSON answer per line
on stdout, with the request's id:
  {"id", "op": "transcribe", "pcm", "model", "models_dir", "language"}
      pcm is base64 16-bit mono PCM at 16 kHz; answers {"id", "text", "language",
      "probability"}: how sure Whisper is of the language, from 0 to 1.
  {"id", "op": "speak", "text", "voice", "voices_dir"}
      answers {"id", "pcm", "rate"}: base64 16-bit mono PCM at the voice's rate.
  {"id", "op": "speak", "engine": "kokoro", "text", "voice", "lang", "model", "voices"}
      reads in a Kokoro voice, such as af_heart, from the downloaded model
      and voices files; lang is espeak's, such as en-us. Answers as above,
      at 24 kHz.
  {"id", "op": "speak", "engine": "kitten", "text", "voice", "lang", "model"}
      reads in a Kitten TTS 2 mini voice, such as Eleanor, from the model
      folder (toskar-core#1304); runs in Kitten's own environment. Answers
      as above, at 24 kHz.
  {"id", "op": "speak", "engine": "voxcpm", "backend", "text", "model", "reference"}
      reads in a voice made from a recording (toskar-core#1319): VoxCPM2
      from the model folder, cloning reference, a WAV file; no reference
      reads in the model's own voice. backend is mlx (Apple silicon) or
      torch; runs in cloning's own environment. Answers as above, at the
      model's rate (48 kHz).
      Piper, Kokoro and Kitten with "sounds": true also answer "sounds",
      [{"Symbol", "Seconds"}]: the phonetic symbols read, in order, with how
      long each lasts, or 0 for all of them when the voice doesn't say
      (toskar-core#1551).
  {"id", "op": "fetch", "repo", "revision", "dir", "patterns"}
      downloads a Hugging Face repository's files at a revision into dir.
  {"id", "op": "turn", "pcm", "model"}
      whether the person has finished speaking (toskar-core#1403): Smart
      Turn v3 on the last 8 s of the turn, pcm as for transcribe; model is
      its ONNX file. Answers {"id", "finished"}: the probability, 0 to 1.
  {"id", "op": "ping"} answers {"id"}.
Any failure answers {"id", "error"}; the worker goes on.
"""
import base64
import io
import json
import os
import subprocess
import sys
import wave

whisper = {}
turns = {}
voices = {}
kokoro = {}
kitten = {}
voxcpm = {}
# The Piper voices asked for their sounds' timing.
timed = set()


def transcribe(req):
    import numpy as np
    from faster_whisper import WhisperModel

    name = req.get("model") or "base"
    model = whisper.get(name)
    if model is None:
        model = WhisperModel(name, device="cpu", compute_type="int8", download_root=req["models_dir"])
        whisper[name] = model
    pcm = np.frombuffer(base64.b64decode(req["pcm"]), dtype=np.int16).astype(np.float32) / 32768.0
    # The turn was already cut at the person's pauses; one beam is enough
    # for a sentence or two, and much faster.
    language = req.get("language") or None
    segments, info = model.transcribe(pcm, language=language, beam_size=1, vad_filter=False,
                                      condition_on_previous_text=False)
    probability = float(info.language_probability or 0)
    among = [a for a in (req.get("languages") or []) if a]
    if language is None and among:
        # The household speaks only these (#1494): the likeliest of them,
        # so a short Spanish "Sí" isn't heard as English "See." or as Thai.
        probs = {lang: p for lang, p in (info.all_language_probs or [])}
        total = sum(probs.get(a, 0.0) for a in among)
        best = max(among, key=lambda a: probs.get(a, 0.0))
        if best != info.language:
            segments, info = model.transcribe(pcm, language=best, beam_size=1, vad_filter=False,
                                              condition_on_previous_text=False)
        probability = probs.get(best, 0.0) / total if total > 0 else 0.0
        info_language = best
    else:
        info_language = info.language
    # Whisper writes words even for noise, such as "Thank you." for a fan:
    # a segment it rates as probably not speech, and isn't sure of, is left
    # out, by Whisper's own rule (#795).
    text = " ".join(s.text.strip() for s in segments
                    if not (s.no_speech_prob > 0.6 and s.avg_logprob < -1.0)).strip()
    return {"text": text, "language": info_language, "probability": probability}


def protobuf_fields(data, at, end):
    """The length-delimited fields of the protobuf message in data[at:end],
    each its number, start and end."""
    def varint(i):
        n = shift = 0
        while True:
            byte = data[i]
            i += 1
            n |= (byte & 127) << shift
            shift += 7
            if byte < 128:
                return n, i

    while at < end:
        key, at = varint(at)
        kind = key & 7
        if kind == 2:
            size, at = varint(at)
            yield key >> 3, at, at + size
            at += size
        elif kind == 0:
            _, at = varint(at)
        elif kind == 1:
            at += 8
        elif kind == 5:
            at += 4
        else:
            raise ValueError("not a model file")


def with_timing(model):
    """A Piper voice's model file that also answers how long each sound
    lasts, or None when it doesn't work that out in one place. That's the
    voice's only Ceil step; naming it as an output is all it takes, as
    piper.patch_voice_with_alignment does with the onnx package, which is
    large and not installed. Protobuf joins a message given twice, so the
    output goes on the end: graph (7), output (12), name (1)."""
    names = []
    for field, start, end in protobuf_fields(model, 0, len(model)):
        if field != 7:
            continue
        for part, node, node_end in protobuf_fields(model, start, end):
            if part != 1:
                continue
            op = out = b""
            for item, a, b in protobuf_fields(model, node, node_end):
                if item == 4:
                    op = model[a:b]
                elif item == 2:
                    out = model[a:b]
            if op == b"Ceil":
                names.append(out)
    if len(names) != 1:
        return None

    def message(field, body):
        size, n = b"", len(body)
        while n > 127:
            size += bytes([n & 127 | 128])
            n >>= 7
        return bytes([field << 3 | 2]) + size + bytes([n]) + body

    return model + message(7, message(12, message(1, names[0])))


def time_sounds(v, req):
    """Has a loaded Piper voice say how long its sounds last, once. One that
    can't still says which sounds it read."""
    name = req["voice"]
    if name in timed:
        return
    timed.add(name)
    try:
        import onnxruntime as ort

        if len(v.session.get_outputs()) > 1:
            return
        with open(os.path.join(req["voices_dir"], name + ".onnx"), "rb") as f:
            model = with_timing(f.read())
        if model:
            v.session = ort.InferenceSession(model, providers=v.session.get_providers())
    except Exception as e:  # noqa: BLE001 - the voice reads as well without
        print("no sound timing for %s: %s" % (name, e), file=sys.stderr)


def voice_for(req):
    from piper import PiperVoice
    from piper.phonemize_espeak import ESPEAK_DATA_DIR

    name = req["voice"]
    v = voices.get(name)
    if v is not None:
        return v
    model = os.path.join(req["voices_dir"], name + ".onnx")
    if not os.path.exists(model):
        subprocess.run([sys.executable, "-m", "piper.download_voices", "--data-dir", req["voices_dir"], name],
                       check=True, stdout=sys.stderr)
    # espeak-ng ignores a data path longer than about 160 characters and
    # looks where Piper was built instead, so give it a relative one.
    os.chdir(os.path.dirname(ESPEAK_DATA_DIR))
    v = PiperVoice.load(model, espeak_data_dir=os.path.basename(ESPEAK_DATA_DIR), download_dir=req["voices_dir"])
    voices[name] = v
    return v


def short_espeak():
    """espeak-ng ignores a data path longer than about 160 characters (see
    voice_for), so Kokoro's goes through a link with a short one. Piper's
    relies on the working folder, which this leaves as it is."""
    import tempfile

    import espeakng_loader
    from kokoro_onnx.config import EspeakConfig

    data = espeakng_loader.get_data_path()
    if len(data) > 120:
        link = os.path.join(tempfile.mkdtemp(prefix="tk"), "d")
        try:
            os.symlink(data, link, target_is_directory=True)
            data = link
        except OSError:
            pass  # Windows without the right to link: the long path it is
    return EspeakConfig(data_path=data, lib_path=espeakng_loader.get_library_path())


def speak_kokoro(req):
    import numpy as np
    from kokoro_onnx import Kokoro

    k = kokoro.get(req["model"])
    if k is None:
        k = Kokoro(req["model"], req["voices"], espeak_config=short_espeak())
        kokoro[req["model"]] = k
    samples, rate = k.create(req["text"], voice=req["voice"], speed=float(req.get("speed", 1.0)), lang=req["lang"])
    pcm = (np.clip(samples, -1.0, 1.0) * 32767).astype("<i2").tobytes()
    out = {"pcm": base64.b64encode(pcm).decode("ascii"), "rate": rate}
    if req.get("sounds"):
        # Its model doesn't say how long each sound lasts.
        try:
            out["sounds"] = sounds((c, 0) for c in k.tokenizer.phonemize(req["text"], req["lang"]))
        except Exception as e:  # noqa: BLE001 - the audio is what matters
            print("no sounds from Kokoro: %s" % e, file=sys.stderr)
    return out


def sounds(pairs):
    return [{"Symbol": s, "Seconds": round(float(t), 4)} for s, t in pairs]


def note_runs(m):
    """Keeps what each run of Kitten's model read and how long each symbol
    lasted, which generate leaves out of its answer."""
    m.toskar_runs = []
    run = getattr(m, "_run", None)
    if run is None:
        return

    def noted(lang, tokens, *args, **kw):
        wav, dur = run(lang, tokens, *args, **kw)
        m.toskar_runs.append((list(tokens), [int(d) for d in dur], len(wav)))
        return wav, dur

    m._run = noted


def kitten_sounds(m, runs, samples):
    """The sounds of what Kitten just read. It trims each piece's silent
    ends, but not the first one's start, and puts a short gap between
    pieces: when that doesn't add up to the audio, as after an update that
    does it another way, the sounds come without their times."""
    symbols = {i: c for c, i in m.vocab.items()}
    rate = m.sample_rate
    out = []
    total = 0
    kept = [max(1, round(n / max(sum(dur), 1))) for _, dur, n in runs]
    ends = []
    for i, ((tokens, dur, n), step) in enumerate(zip(runs, kept)):
        dur = list(dur)
        if i > 0:
            dur[0] = min(dur[0], 1)
        dur[-1] = min(dur[-1], 1)
        out += [(symbols.get(t, " "), d * step / rate) for t, d in zip(tokens, dur)]
        total += sum(dur) * step
        ends.append(len(out))
    if len(runs) > 1:
        gap = (samples - total) / (len(runs) - 1)
        if 0 <= gap < rate:
            for end in reversed(ends[:-1]):
                out.insert(end, (" ", gap / rate))
            total = samples
    if abs(total - samples) > rate / 20:
        out = [(s, 0) for s, _ in out]
    return sounds(out)


def speak_kitten(req):
    import numpy as np
    from kittenml.kittentts2_tiny import KittenTTS2Tiny

    m = kitten.get(req["model"])
    if m is None:
        m = KittenTTS2Tiny(req["model"])
        note_runs(m)
        kitten[req["model"]] = m
    runs = getattr(m, "toskar_runs", [])
    runs.clear()
    samples = m.generate(req["text"], voice=req["voice"], language=req["lang"], speed=float(req.get("speed", 1.0)))
    pcm = (np.clip(samples, -1.0, 1.0) * 32767).astype("<i2").tobytes()
    out = {"pcm": base64.b64encode(pcm).decode("ascii"), "rate": m.sample_rate}
    if req.get("sounds"):
        try:
            out["sounds"] = kitten_sounds(m, runs, len(samples))
        except Exception as e:  # noqa: BLE001 - the audio is what matters
            print("no sounds from Kitten: %s" % e, file=sys.stderr)
    return out


def speak_voxcpm(req):
    import numpy as np

    path = req["model"]
    ref = req.get("reference") or None
    if req.get("backend") == "mlx":
        m = voxcpm.get(path)
        if m is None:
            import mlx.core as mx
            from mlx_audio.tts.utils import load

            # MLX keeps freed memory for reuse, several GB of it here, and
            # is as fast with little: 5.4 GB at most instead of 9.1.
            mx.set_cache_limit(512 << 20)
            m = load(path)
            voxcpm[path] = m
        parts = [np.array(r.audio, dtype=np.float32).reshape(-1) for r in m.generate(req["text"], ref_audio=ref)]
        samples = np.concatenate(parts) if parts else np.zeros(0, dtype=np.float32)
        rate = m.sample_rate
    else:
        m = voxcpm.get(path)
        if m is None:
            from voxcpm import VoxCPM

            # No torch.compile: it takes minutes at each start, and fails
            # on some GPUs, such as AMD's through ROCm.
            m = VoxCPM(voxcpm_model_path=path, enable_denoiser=False, optimize=False)
            voxcpm[path] = m
        samples = np.asarray(m.generate(text=req["text"], reference_wav_path=ref), dtype=np.float32).reshape(-1)
        rate = m.tts_model.sample_rate
    pcm = (np.clip(samples, -1.0, 1.0) * 32767).astype("<i2").tobytes()
    device = "mlx" if req.get("backend") == "mlx" else str(getattr(m.tts_model, "device", "cpu")).split(":")[0]
    return {"pcm": base64.b64encode(pcm).decode("ascii"), "rate": int(rate), "device": device}


def turn(req):
    """Smart Turn v3 (BSD-2-Clause, pipecat-ai/smart-turn): a Whisper Tiny
    encoder that hears from the audio whether a sentence sounds finished.
    Its features are Whisper's log-mel over 8 s, from the end of the turn,
    padded with silence before it, as its reference inference does."""
    import numpy as np
    import onnxruntime as ort
    from faster_whisper.feature_extractor import FeatureExtractor

    path = req["model"]
    session = turns.get(path)
    if session is None:
        so = ort.SessionOptions()
        so.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
        so.inter_op_num_threads = 1
        so.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
        session = ort.InferenceSession(path, sess_options=so, providers=["CPUExecutionProvider"])
        turns[path] = (session, FeatureExtractor(feature_size=80, chunk_length=8))
        session = turns[path]
    model, features = session
    n = 8 * 16000
    pcm = np.frombuffer(base64.b64decode(req["pcm"]), dtype=np.int16).astype(np.float32) / 32768.0
    pcm = pcm[-n:]
    # The feature extractor's do_normalize: zero mean and unit variance over
    # the audio itself, before the padding, which stays 0 (#1460). Over the
    # padded 8 s, a short turn came out louder than the model was trained on.
    if len(pcm):
        pcm = (pcm - pcm.mean()) / np.sqrt(pcm.var() + 1e-7)
    if len(pcm) < n:
        pcm = np.concatenate([np.zeros(n - len(pcm), dtype=np.float32), pcm])
    mel = features(pcm, padding=0)[:, :800].astype(np.float32)
    if mel.shape[1] < 800:
        mel = np.pad(mel, ((0, 0), (0, 800 - mel.shape[1])))
    out = model.run(None, {"input_features": mel[np.newaxis, :, :]})
    return {"finished": float(np.asarray(out[0]).reshape(-1)[0])}


def fetch(req):
    from huggingface_hub import snapshot_download

    snapshot_download(repo_id=req["repo"], revision=req["revision"], local_dir=req["dir"],
                      allow_patterns=req["patterns"])
    return {}


def speak_piper_sounds(req, v, syn):
    time_sounds(v, req)
    pcm, made, rate = [], [], v.config.sample_rate
    for chunk in v.synthesize(req["text"], syn_config=syn, include_alignments=True):
        pcm.append(chunk.audio_int16_bytes)
        rate = chunk.sample_rate
        if chunk.phoneme_alignments:
            made += [(a.phoneme, a.num_samples / rate) for a in chunk.phoneme_alignments]
        else:
            made += [(p, 0) for p in chunk.phonemes]
    return {"pcm": base64.b64encode(b"".join(pcm)).decode("ascii"), "rate": rate, "sounds": sounds(made)}


def speak(req):
    if req.get("engine") == "kokoro":
        return speak_kokoro(req)
    if req.get("engine") == "kitten":
        return speak_kitten(req)
    if req.get("engine") == "voxcpm":
        return speak_voxcpm(req)
    v = voice_for(req)
    syn = None
    speed = float(req.get("speed", 1.0))
    if speed != 1.0:
        # Piper's length scale is how long each sound lasts: slower is longer.
        from piper import SynthesisConfig

        syn = SynthesisConfig(length_scale=v.config.length_scale / speed)
    if req.get("sounds"):
        return speak_piper_sounds(req, v, syn)
    buf = io.BytesIO()
    with wave.open(buf, "wb") as wav:
        v.synthesize_wav(req["text"], wav, syn_config=syn)
    buf.seek(0)
    with wave.open(buf, "rb") as wav:
        rate = wav.getframerate()
        frames = wav.readframes(wav.getnframes())
    return {"pcm": base64.b64encode(frames).decode("ascii"), "rate": rate}


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        req = {}
        try:
            req = json.loads(line)
            op = req.get("op")
            if op == "transcribe":
                out = transcribe(req)
            elif op == "speak":
                out = speak(req)
            elif op == "fetch":
                out = fetch(req)
            elif op == "turn":
                out = turn(req)
            elif op == "ping":
                out = {}
            else:
                raise ValueError("unknown op %r" % op)
        except Exception as e:  # noqa: BLE001 - every failure is answered
            out = {"error": "%s: %s" % (type(e).__name__, e)}
        out["id"] = req.get("id", "")
        sys.stdout.write(json.dumps(out) + "\n")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
