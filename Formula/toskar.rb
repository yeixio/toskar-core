# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.17.5"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.5/toskar-1.17.5-darwin-arm64-headless.tar.gz"
    sha256 "dc5d946cb138fa58bc6b55d3ee790977372dc9babb4c3deb85e973ebb1ab65a2"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.5/toskar-1.17.5-darwin-amd64-headless.tar.gz"
    sha256 "0d172d4e4e114a79f30c793cacdd74d76313e01578d2a2f1c7e0ba1d01e5337c"
  end

  def install
    bin.install "toskar"
    bin.install "toskarctl"
    # The names from before the rename, for launchd agents and MCP settings
    # that run them by path.
    bin.install_symlink bin/"toskar" => "yggdrasil-daemon"
    bin.install_symlink bin/"toskarctl" => "yggctl"
    bash_completion.install "completions/toskarctl.bash" => "toskarctl"
    bash_completion.install_symlink bash_completion/"toskarctl" => "yggctl"
    zsh_completion.install "completions/_toskarctl"
    fish_completion.install "completions/toskarctl.fish"
    fish_completion.install_symlink fish_completion/"toskarctl.fish" => "yggctl.fish"
    (share/"yggdrasil").install "web"
  end

  def caveats
    <<~EOS
      Start the daemon, then open the web UI:

        toskar
        open http://127.0.0.1:7331
    EOS
  end
end
