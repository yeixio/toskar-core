# Homebrew formula written by the core release workflow.
class Toskar < Formula
  desc "Local AI daemon and web UI"
  homepage "https://toskar.ai"
  version "1.17.9"
  license "AGPL-3.0-or-later"

  on_arm do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.9/toskar-1.17.9-darwin-arm64-headless.tar.gz"
    sha256 "a20ac392efeb042bedafe391611781a8773fc3820a84071c91814bb9b6d2d548"
  end

  on_intel do
    url "https://github.com/yeixio/toskar-core/releases/download/v1.17.9/toskar-1.17.9-darwin-amd64-headless.tar.gz"
    sha256 "dcbaa70c3247f9bf4fb2fa6bd5811dfaf52b67bef09c1d29e602b6565b9dcfb6"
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
