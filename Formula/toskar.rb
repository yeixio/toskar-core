# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.16.4"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.16.4/toskar-1.16.4-darwin-arm64-headless.tar.gz"
    sha256 "7ae6be9715c4f7074cededa5d6b3596307d505043a6a6f8c51fc9908b89dd45e"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.16.4/toskar-1.16.4-darwin-amd64-headless.tar.gz"
    sha256 "8e1e5b15b9e5e672c2fc4910e710832350df2ffcffcc812669e2c759dd7a8c40"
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
