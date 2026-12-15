class MacUpgrader < Formula
  desc "Interactive terminal UI for upgrading macOS package managers and toolchains"
  homepage "https://github.com/miskith/mac-upgrader"
  version "1.0.0"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/miskith/mac-upgrader/releases/download/v1.0.0/mac-upgrader-v1.0.0-darwin-arm64.tar.gz"
      sha256 "089894d9f37d6e21f1db2eb5f16964d8cb363226a14c078fcd3e76940498da02"
    end

    on_intel do
      url "https://github.com/miskith/mac-upgrader/releases/download/v1.0.0/mac-upgrader-v1.0.0-darwin-amd64.tar.gz"
      sha256 "3c08fa2cfa62fe1dc75bfa4066f3a13877b83c9237940eda79bfff6ec2e3ae8d"
    end
  end

  def install
    bin.install "mac-upgrader"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/mac-upgrader --version")
  end
end
