# Testing CarPlay and the relay without leaving home

CarPlay and the relay used to be checked only in the car or with a phone off
the home network, so each fix needed a trip (#1525). This page is how to
check both from a desk. Use a test copy of Toskar for all of it: its own data
folder and port, never the Toskar you use every day or port 7331.

## The relay, in Docker

`tests/outside` builds a home network, a router, a simulated internet with a
relay, and a device away from home. The device can't reach Core except
through the relay.

```sh
TOSKAR_RELAY_SRC=../toskar-relay go test -tags outside -v -timeout 30m ./tests/outside
```

- `TestAwayRelaySuite` does what the apps do over the relay: a chat answer
  streamed to its end, the events stream, a large download (the model
  store), and speech. Each check prints how long it took.
- `TestRelayRestart` restarts the relay mid-session and waits for the device
  to come back through it.
- The other tests cover the router modes (none, UPnP, PCP, a forwarded port,
  a carrier's NAT) and a changed certificate.

The Outside network workflow runs it on pull requests that change the
connection code.

## The apps over the relay, from home

A development build of the phone app takes `EXPO_PUBLIC_TOSKAR_AWAY=1`. With
it, the app skips home and the direct ways and reaches the computer through
its relay only, so the phone, CarPlay and the watch can be tested as if away
from home while on home Wi-Fi. Release builds ignore it.

```sh
cd toskar-apps/mobile
EXPO_PUBLIC_TOSKAR_AWAY=1 pnpm expo run:ios
```

The watch shows "Via Toskar's relay" when it comes through the relay.

To add latency or loss, use Network Link Conditioner on the Mac (Additional
Tools for Xcode), or `tc qdisc add dev <if> root netem delay 200ms loss 2%`
in the Docker lab.

## CarPlay on the Mac

Two ways, from quickest to closest to a car:

1. **The iOS Simulator.** Run the development build, then choose
   **I/O › External Displays › CarPlay**. Toskar's icon appears on the
   CarPlay screen. The Simulator uses the Mac's microphone and speakers.
2. **Apple's CarPlay Simulator** (Additional Tools for Xcode) with an
   iPhone connected by cable. This uses the phone's real audio session and
   routing, and is the closest to a car without one. It's also the only way
   to test with the phone locked (toskar-apps#543).

Watch the car's voice log while you test:

```sh
# Simulator
xcrun simctl spawn booted log stream --predicate 'subsystem == "ai.toskar.car"'
# A phone by cable: Console.app, select the phone, filter on ai.toskar.car
```

The log has every audio session change (recording or playing only), the
microphone turning on and off, scene changes, interruptions, and each
question asked.

### The check before a release

| Step | Expect in the log |
| --- | --- |
| Open Toskar on the car screen and ask a question | `mic on`, then `mic off` and `audio session playing only` once you stop talking; one `asked` line |
| Let the answer finish, say nothing | `audio session off` a few seconds later |
| Ask again, then switch to Maps or Music mid-answer | `car scene resigned active`, `voice ended`, `audio session off`; the other app's audio comes back |
| Come back to Toskar | `car scene in front`, then one `mic on` |
| Ask, then start Siri | `audio interrupted`, `voice ended` |
| Lock the phone (CarPlay Simulator), ask | Same as the first row, and the whole answer is spoken |
| Repeat with `EXPO_PUBLIC_TOSKAR_AWAY=1` | Same, over the relay |

Each spoken question should start exactly one chat turn on the computer: check
the chat's history on the test copy after the run.

### What still needs the car

- The car's own microphone and road noise.
- The steering-wheel voice button.
- Bluetooth to USB handoff, and a real phone call during an answer.
