# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.16.3"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.16.3/toskar-1.16.3-darwin-arm64-headless.tar.gz"
    sha256 "76725b3a91ee6acc0ebf15c42ffab53df8c34f06bfae4729dfabfde551cba4d9"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.16.3/toskar-1.16.3-darwin-amd64-headless.tar.gz"
    sha256 "10da87a5ea75c16b8be0d608cdc4e04d927ff77e71e1bf498cddb28838993db1"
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
