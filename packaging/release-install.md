## Install

One line, on Linux or macOS. It installs the package or archive below for this computer, checks it against `SHA256SUMS.txt`, and starts Toskar as a service:

```bash
curl -fsSL https://github.com/yeixio/toskar-core/releases/latest/download/install.sh | sh
```

On Windows, download `toskar-…-windows-amd64-setup.exe` below and run it, or in PowerShell: `irm https://github.com/yeixio/toskar-core/releases/latest/download/install.ps1 | iex`. To add a computer to an existing network, use the command `toskarctl join-token create` prints.

macOS. Homebrew installs Toskar Core from this repository. It does not install Toskar Desktop. The short command `brew install yggdrasil` is a different Homebrew cask.

```bash
brew tap yeixio/toskar https://github.com/yeixio/toskar-core
brew install yeixio/toskar/toskar
toskar
```

Or use the headless archive attached to this release:

```bash
tar -xzf toskar-*-darwin-*-headless.tar.gz
cd toskar-*-darwin-*-headless
./toskar
```

Open `http://127.0.0.1:7331`.

Debian and Ubuntu:

```bash
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://toskar.ai/apt/toskar.asc | sudo tee /etc/apt/keyrings/toskar.asc > /dev/null
echo "deb [signed-by=/etc/apt/keyrings/toskar.asc] https://raw.githubusercontent.com/yeixio/toskar-core/apt stable main" | sudo tee /etc/apt/sources.list.d/toskar.list
sudo apt-get update
sudo apt-get install toskar
```

RPM packages for x86_64 and aarch64 are attached to this release. Install one with `sudo rpm -i` or `sudo dnf install`.

Windows amd64, without the installer. The headless archive attached to this release is not code-signed.

```bash
tar -xzf toskar-*-windows-amd64-headless.tar.gz
cd toskar-*-windows-amd64-headless
./toskar.exe
```

Open `http://127.0.0.1:7331`.

## Known limits

Binaries are not code-signed, so Windows may warn before it runs the installer: choose More info, then Run anyway. The apt repository is signed (key fingerprint `7124 28C8 E821 E64C D418 32F5 2D28 4623 90D0 C604`); a source added before 1.8.3 with `[trusted=yes]` moves to the signed form when the package upgrades. A bearer token on plain HTTP does not encrypt traffic. A clean install of the Intel Mac archive has not been recorded in the repository.
