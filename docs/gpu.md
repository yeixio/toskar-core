# GPU acceleration

A model answers several times faster on a graphics card than on the CPU. Toskar uses the GPU when one is usable, and shows whether each model actually runs on it.

## Check whether a model is on the GPU

Each running model has a status on **Models › Running** and on the **Performance** overview:

| Status | Meaning |
| --- | --- |
| **GPU** (green) | The whole model is on the graphics card. |
| **Partly on GPU** (amber) | The model doesn't fit in the GPU's memory, so part of it runs on the slower CPU. A smaller model, or a smaller version of the same one, fits completely. |
| **CPU only** (red) | This computer has a GPU that isn't being used. See [Troubleshooting](#troubleshooting). |
| **CPU** (grey) | This computer has no GPU Toskar can use. That's expected, not an error. |

Select the status to see the device, how many of the model's layers are on the GPU, and the GPU memory it uses. Toskar reads all of this from llama.cpp's own report when it loads the model, so it shows what happened, not what the hardware could do.

**Diagnostics** has a **GPU acceleration** row with the same states. When something this computer needs for its GPU is missing, such as the Vulkan drivers, NVIDIA's driver, or permission to use the card, the row lists each piece with the command that fixes it here, ready to copy. `GET /api/v1/health` gives the same summary in `acceleration`, and `GET /api/v1/models/running` gives the details for each model (see [the API](api.md#gpu-acceleration)).

The **Performance** overview also shows each computer's live CPU and memory, and each GPU's use, video memory, temperature, and power, with the last hour as a line. **Activity** marks each reply GPU or CPU.

## What each computer needs

| Computer | GPU support | What Toskar installs | What you install |
| --- | --- | --- | --- |
| Mac with Apple silicon | Metal, built in | Everything | Nothing |
| Mac with Intel and an AMD card | Metal, built in | Everything | Nothing |
| Linux with AMD or Intel graphics | Vulkan | The `.deb` and `.rpm` recommend the Vulkan loader, Mesa's Vulkan drivers, `vulkan-tools`, and `pciutils`, so apt and dnf install them; the service user joins the `render` and `video` groups | Nothing, unless your package manager skips recommended packages |
| Linux with an NVIDIA card | Vulkan, through NVIDIA's driver | Everything else | NVIDIA's driver (the installer prints the command for your distribution) |
| Windows | Vulkan, through the card maker's driver | Everything else | The card maker's driver, if Windows is still using its basic display driver (the installer says so) |
| Docker | Vulkan, with the card passed in | Nothing | Build the `gpu` image and pass the card in ([below](#docker)) |

llama.cpp, which runs the models, is downloaded the first time a model starts. On Linux and Windows Toskar picks its Vulkan build when it finds a usable GPU, and its CPU build otherwise. If a GPU becomes usable later, such as after installing a driver, Toskar switches to the Vulkan build the next time it starts with no model running.

On an NVIDIA card, a model bigger than the card runs faster on llama.cpp's CUDA build, so Toskar downloads that too (about 700 MB) the first time you start one, and uses it for those models from their next start. See [Runtimes](runtimes.md#the-cuda-build-for-models-bigger-than-an-nvidia-card).

[Measured speeds](measured-speeds.md) has what one graphics card does with several people at once, a long chat, and a model that only partly fits.

Image and video generation (stable-diffusion.cpp; models and what each needs in [Image and video models](media-models.md)) choose their build the same way, with the same check: Metal on a Mac, Vulkan on Linux and Windows when a GPU has a Vulkan driver, and the CPU build otherwise. The Vulkan builds are 30–37 MB, so they're used rather than the CUDA (about 900 MB on Windows) and ROCm (200–280 MB) builds.
- **Falling back:** a Vulkan build that can't start on the GPU, such as when no device is found or the driver won't load, is replaced by the CPU build, which makes the picture or clip. The computer keeps the CPU build after that. Other errors, such as running out of memory, don't switch builds.
- **Switching:** the Tools page says which build makes them, with **Use the GPU build** or **Use the CPU build** to switch. Images and video share the program, so switching changes both.
- **Upgrading an older setup:** a setup from before GPU builds on Linux or Windows keeps the CPU build until **Use the GPU build** is pressed.

### Linux: AMD and Intel

The packages take care of this. To check, or to set it up by hand where recommended packages were skipped:

```bash
sudo apt-get install libvulkan1 mesa-vulkan-drivers vulkan-tools pciutils
```

On Fedora: `sudo dnf install vulkan-loader mesa-vulkan-drivers vulkan-tools pciutils`. On Arch: `sudo pacman -S vulkan-icd-loader vulkan-radeon vulkan-intel vulkan-tools pciutils`.

The card should appear as a GPU here:

```bash
vulkaninfo --summary | grep -E "deviceName|deviceType"
```

The system service runs as the `yggdrasil` user, which needs the `render` group to open the card. The package adds it; to check:

```bash
id -nG yggdrasil
```

If `render` is missing, add it and restart:

```bash
sudo usermod -a -G render,video yggdrasil && sudo systemctl restart toskar
```

Toskar run from your own login, such as the desktop app, already has access to the card.

### Linux: NVIDIA

Install NVIDIA's driver, then restart the computer:

- Ubuntu: `sudo ubuntu-drivers install`
- Fedora: `sudo dnf install akmod-nvidia`, from [RPM Fusion](https://rpmfusion.org/Howto/NVIDIA)
- Debian: `sudo apt-get install nvidia-driver`, from [non-free-firmware](https://wiki.debian.org/NvidiaGraphicsDrivers)

`nvidia-smi` should then list the card. The driver brings Vulkan with it, which Toskar uses.

### Windows

The card maker's driver provides Vulkan (`C:\Windows\System32\vulkan-1.dll`). Windows' basic display driver doesn't. If the installer says the card needs its driver, get it from [NVIDIA](https://www.nvidia.com/Download/index.aspx), [AMD](https://www.amd.com/en/support/download/drivers.html), or [Intel](https://www.intel.com/content/www/us/en/download-center/home.html), then restart Toskar.

### Docker

The default image runs on the CPU. For an AMD or Intel card, build the `gpu` target, which adds Vulkan and Mesa's drivers, and pass the card in:

```bash
docker build --target gpu -t toskar:gpu .
```

```bash
docker run -d -p 7331:7331 -e TOSKAR_API_KEY=… -v toskar-data:/data \
  --device /dev/dri --group-add "$(getent group render | cut -d: -f3)" toskar:gpu
```

For an NVIDIA card, install the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) and replace the device options with `--gpus all -e NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics`.

Rootless Docker drops your supplementary groups inside the container, so `--group-add` doesn't help there. Let every user on the computer open render devices instead (they give GPU compute and rendering, not the display):

```bash
echo 'SUBSYSTEM=="drm", KERNEL=="renderD*", MODE="0666"' | sudo tee /etc/udev/rules.d/70-render-nodes.rules
sudo udevadm control --reload && sudo udevadm trigger --subsystem-match=drm
```

A model's status says whether the card was found inside the container. Without the card, the daemon doesn't count it, so it doesn't recommend models sized for memory it can't use.

## Troubleshooting

When a model isn't fully on the GPU, its status says why. Diagnostics shows the same reason.

**The installed llama.cpp runs on the CPU only** (`cpu_build`). It was installed before a usable GPU was found, such as before a driver was installed. Stop your models, then quit and reopen Toskar: it installs the Vulkan build when it starts with no model running.

**The model doesn't fit in the GPU's memory** (`gpu_memory`). Part of it runs on the CPU. Choose a smaller model, or a smaller version (a lower quantization) of the same one. Closing other programs that use the GPU, such as games, frees memory too. Models shows how well each model fits.

**llama.cpp couldn't use the GPU** (`gpu_unavailable`). The Vulkan build found no GPU it could use. On Linux, check the [Vulkan packages](#linux-amd-and-intel) and the [render group](#linux-amd-and-intel), or install [NVIDIA's driver](#linux-nvidia). On Windows, install the [card maker's driver](#windows). Then restart Toskar.

**This computer has no GPU Toskar can use** (`no_gpu`). Models run on the CPU, which works; smaller models answer faster. A computer with a GPU can join this one ([Connect your computers](clustering.md)) and run the models for it.

## Stepping aside for games

On Linux and Windows, while another program works this computer's graphics card, Toskar leaves the card to it (#1363). The switch is `step_aside`, **Step aside for games** in Settings, on by default.

- **It starts** when programs other than Toskar hold at least 2.5 GB of the card's memory and keep it at least 30% busy for 20 seconds. Toskar looks every 10 seconds while a model is loaded, and every 30 otherwise.
- **While it lasts**, loaded models are unloaded, after any answer they are writing. One kept running stays. A model that starts then runs on the processor (`--device none`). Placement prefers another computer that has the model. A chat on Auto uses a model a paired computer has, or else the largest installed that needs at most 7 GB. The turn's steps say what happened.
- **It ends** when those programs hold less than 2.5 GB for 3 minutes, or leave the card under 10% busy for 15. The models Toskar keeps ready load again.

How it tells other programs from its own:

| System | Memory | Use |
| --- | --- | --- |
| Windows | The per-process GPU counters, less Toskar and the programs it started | The same, for 3D and video encoding |
| Linux, NVIDIA | The card's total from `nvidia-smi`, less Toskar's model servers | Each program's from `nvidia-smi pmon`, or the card's total where the driver doesn't tell them apart |
| Linux, AMD | The card's total from the kernel, less what Toskar's processes hold | The card's total |
| Linux, Intel (cards with their own memory) | See below | How much of the time the card is awake |

While Toskar itself is answering on the card, or making a picture or clip, nothing changes. A `llama-server` that isn't this Toskar's counts as another Toskar, not as a program to step aside for. When its memory can't be read, Toskar doesn't step aside.

**Training pauses** while Toskar steps aside, on the PyTorch trainer (NVIDIA). It finishes the step it's on, moves the model to the computer's memory, and frees the card's. It goes on from there once Toskar comes back and the card has room again, and `progress.paused` says so meanwhile. On Linux, a game that starts during training is noticed only where `nvidia-smi pmon` works. Otherwise the card's total can't be told from the training's own work.

**Intel cards on Linux** need a driver that says how long the card sleeps: `xe`, or `i915`. The kernel says how much of the card's memory is in use only to a program with the `CAP_PERFMON` capability. Without it, Toskar adds up what the programs of its own user hold, which covers a Toskar you start yourself, but not the `toskar` service, which runs as a user of its own. To let the service see it, run:

```bash
sudo mkdir -p /etc/systemd/system/toskar.service.d && printf '[Service]\nAmbientCapabilities=CAP_PERFMON\n' | sudo tee /etc/systemd/system/toskar.service.d/perfmon.conf && sudo systemctl daemon-reload && sudo systemctl restart toskar
```

`CAP_PERFMON` also lets Toskar, and the programs it starts, read other performance figures of the whole computer, so the service doesn't have it unless you add it.
