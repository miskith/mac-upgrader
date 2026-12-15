class MacUpgrader < Formula
  desc "Interactive terminal UI for upgrading macOS package managers and toolchains"
  homepage "https://github.com/miskith/mac-upgrader"
  version "1.0.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/miskith/mac-upgrader/releases/download/v1.0.0/mac-upgrader-v1.0.0-darwin-arm64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end

    on_intel do
      url "https://github.com/miskith/mac-upgrader/releases/download/v1.0.0/mac-upgrader-v1.0.0-darwin-amd64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end
  end

  def install
    bin.install "mac-upgrader"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/mac-upgrader --version")
  end
end
