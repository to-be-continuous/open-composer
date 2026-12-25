{ lib, ... }: {
  perSystem =
    { pkgs, ... }:
    let
      # Avoid Go 1.27.4 stdlib vulnerability GO-2026-7038 (CVE-2026-97050, fixed in 1.27.5).
      # Automatically switches back to pkgs.go once nixpkgs provides Go >= 1.27.5.
      goPkg = if lib.versionAtLeast pkgs.go.version "1.27.5" then pkgs.go else pkgs.go_1_26;
      buildGo = pkgs.buildGoModule.override { go = goPkg; };

      # Override nixpkgs nilaway (2025-03-07) whose vendored x/tools v0.31.0 panics on Go 1.27 AST.
      nilawayPkg = buildGo {
        pname = "nilaway";
        version = "0-unstable-2026-12-23";
        src = pkgs.fetchFromGitHub {
          owner = "uber-go";
          repo = "nilaway";
          rev = "00f5cfdb2c05aea891c2ce57984906bc5e1c03ff";
          hash = "sha256-KFODD+aqv0hEnnCPIIxK21Fi5fHEqZ1iF+halpI+AW8=";
        };
        vendorHash = "sha256-zI8rEKJ6VcVXJ6Oml34cQyM6crkDVYLuaO9FJgWn0Kg=";
        subPackages = [ "cmd/nilaway" ];
        excludedPackages = [ "tools" ];
        ldflags = [
          "-s"
          "-w"
        ];
        doCheck = false;
      };
    in
    {
      treefmt.programs.gofumpt = {
        enable = true;
        extra = true;
      };

      harness = {
        mkShell = lib.mkDefault pkgs.mkShell;

        hardeningDisable = [ "fortify" ];

        packages = [
          goPkg
          pkgs.gcc
          pkgs.gci
          pkgs.go-tools
          pkgs.gofumpt
          pkgs.golangci-lint
          pkgs.gopls
          pkgs.gosec
          pkgs.gotools
          pkgs.govulncheck
          nilawayPkg
          pkgs.osv-scanner
        ];

        env = {
          GOTOOLCHAIN = "local";
          GOWORK = "off";
        };
      };

      packages.default = lib.mkDefault (buildGo {
        pname = "open-composer";
        version = "0.1.0";
        src = lib.cleanSource ../..;
        vendorHash = "sha256-4iSQiq5eoDQYJlgwdKoiB/9EFsrgD+LPplql4f3hWfk=";
        subPackages = [ "cmd/open-composer" ];

        env = {
          CGO_ENABLED = 0;
          GOTOOLCHAIN = "local";
          GOWORK = "off";
        };

        ldflags = [
          "-s"
          "-w"
        ];

        buildFlags = [
          "-trimpath"
          "-buildmode=pie"
          "-buildvcs=false"
        ];
      });
    };
}
