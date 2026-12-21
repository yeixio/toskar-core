# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.17.10"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.10/toskar-1.17.10-darwin-arm64-headless.tar.gz"
    sha256 "6fb68bd08bde21e020a98de8e5d818b9daff9b82a1dacce31c24146beb5b312e"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.10/toskar-1.17.10-darwin-amd64-headless.tar.gz"
    sha256 "c48ea1c1b13ce2b567d8ab50613e6d034c6ae895c3db79145ae368734393a2a0"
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
