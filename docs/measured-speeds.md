# Measured speeds

What Toskar's own benchmarks (Settings › Performance), and one engine Toskar doesn't include, measured on one of our computers. They are for judging what a card like this one can do, and for comparing with your own: run the same tests on yours. [Quality](quality.md) says how often models are right, and [Image and video models](media-models.md) has the times for pictures and clips.

## Qwen3.5 9B on an RX 7900 XTX

Measured on 2026-12-28 with Qwen3.5 9B (Q4_K_M, 5.7 GB) on an AMD Radeon RX 7900 XTX with 24 GB, a Ryzen 9 7950X, Linux, and llama.cpp b13743 with Vulkan. Each number is the median or total of two runs. The computer also does other work in the background, so small differences mean nothing.

### Several people at once

The model answers up to 4 at the same time; more wait their turn. All together and each person are in tokens a second.

| Prompt | At once | All together | Each person | Wait for the first word | Energy for 1,000 tokens |
| --- | --- | --- | --- | --- | --- |
| 512 tokens | 1 | 123 | 123 | 0.2 s | 0.9 Wh |
| | 2 | 135 | 77 | 1.2 s | 0.9 Wh |
| | 4 | 357 | 90 | 0.9 s | 0.4 Wh |
| | 8 | 369 | 93 | 2.3 s | 0.4 Wh |
| 4,096 tokens | 1 | 120 | 120 | 1.6 s | 1.9 Wh |
| | 2 | 134 | 56 | 3.2 s | 1.9 Wh |
| | 4 | 347 | 58 | 5.4 s | 1.4 Wh |
| | 8 | 333 | 28 | 8.6 s | 1.4 Wh |
| 16,384 tokens | 1 | 102 | 102 | 6.6 s | 5.5 Wh |
| | 2 | 83 | 23 | 11.2 s | 5.1 Wh |
| | 4 | 298 | 15 | 18.4 s | 5.2 Wh |
| | 8 | 301 | 7 | 30.8 s | 5.1 Wh |

- Four people get about three times the work out of the card that one does, for less than half the energy per token with short prompts.
- With long prompts, each person's speed drops much more, because the card also reads the others' prompts while it writes.
- Two at once gains almost nothing here, at every length. We don't know why yet.
- Energy is the graphics card's only.

### A long chat

Over 24 messages, up to 5,900 tokens, the speed went from 123 to 118 tokens a second and the wait for the first word stayed at about 0.2 seconds, because the model remembers the chat so far. One message, the second, waited 1.6 seconds.

### Partly on the graphics card

| Layers on the card | Graphics memory | Writes | Reads | Wait for the first word |
| --- | --- | --- | --- | --- |
| All 33 | 5.6 GB | 122 tokens/s | 2,151 tokens/s | 0.5 s |
| 24 | 4.4 GB | 21 tokens/s | 1,189 tokens/s | 0.9 s |
| 16 | 3.3 GB | 12 tokens/s | 865 tokens/s | 1.2 s |
| 8 | 2.3 GB | 8 tokens/s | 659 tokens/s | 1.5 s |
| None | none | 6 tokens/s | 151 tokens/s | 6.7 s |

The first quarter that leaves the card costs most of the speed. A smaller model that fits completely is usually the better choice.

### Tools and pictures

| Question | Reads first | Wait for the first word | Wait at the next message |
| --- | --- | --- | --- |
| Alone | 76 tokens | 0.2 s | 0.2 s |
| With Toskar's tools | 3,365 tokens | 1.3 s | 0.2 s |
| With a picture | 838 tokens | 1.0 s | 0.2 s |

### Not measured

- **Guessing ahead:** a model that can see pictures, as this one can, doesn't guess ahead yet.
- **Several computers together.**
- **Other programs,** such as Ollama or LM Studio.

## A model four times bigger than the card: Qwen3.8-Flash-Next with Avalon

[Avalon](https://github.com/freriadoc/Avalon) (MIT) is a version of llama.cpp made for one model, Qwen3.8-Flash-Next (125B, 91 GB on disk). The model has hundreds of experts and uses 10 of them for each token. Avalon keeps the busiest ones on the card, more in memory, and reads the rest from the drive. **Toskar doesn't include it** (what comes next is in [#1839](https://github.com/yeixio/toskar-core/issues/1839)).

Measured on 2026-12-29 (Avalon 1f5093d9f, ROCm 7.2.4) on the computer above, with 60 GB of memory and an NVMe drive. The server could use 48 GB. Answers are 512 tokens, and prompts are read at the speed under "Reads".

| Case | Writes | With its draft model | Reads | Avalon's own numbers (RX 7900 XT) |
| --- | --- | --- | --- | --- |
| 32k tokens in the chat | 62 and 63 tokens/s | 96 and 121 | 2,300 to 3,200 tokens/s | 62, and 88 with the draft |
| 131k | 64 and 68 | 111 and 91 | 2,100 to 3,100 | 61, and 88 |
| 250k | 56 and 61 | 91 and 90 | 1,100 to 2,400 | 57, and 81 |
| Short, held to 28 GB of memory | | 95 to 111 | | about 88 with 32 GB |
| Short, held to 14 GB of memory | | 44 to 58 | | about 49 with 16 GB |

- Its claims hold on our card, which is a step up from theirs.
- With 28 GB of memory it's about as fast as with 48 once it's warm. With 14 GB it's about half as fast.
- On GSM8K's first 200 math problems it got 196 right (98%).
- On Toskar's [quality set](quality.md) it got 69 of 72 cases right (96%), 3 of 3 long tasks, and 6 of 8 coding tasks. The set's other 5 cases need more than a model server.
- **It wasn't stable.** It went over the 48 GB it was allowed, and the system killed it: once as this set began in an earlier run, then twice in those 15 minutes. The test started it again and asked the question once more.
- In a container, ROCm finds no card unless the container gets the device of every AMD graphics chip, the processor's own included. Without a card, Avalon wrote 2 to 5 tokens a second.
- A memory limit on the server isn't the same as a computer with that much memory, where the system and the driver need some too.
