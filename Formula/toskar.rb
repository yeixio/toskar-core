# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.18.2"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.18.2/toskar-1.18.2-darwin-arm64-headless.tar.gz"
    sha256 "17a7720d1963d01a855ed72dbbd8c6708e6997c73e9df11482287f84fff0fc53"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.18.2/toskar-1.18.2-darwin-amd64-headless.tar.gz"
    sha256 "6e0adaca77becd4696f9b7cf811b2fc442f5a17f1e857611608fb24ed67bbf2f"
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
