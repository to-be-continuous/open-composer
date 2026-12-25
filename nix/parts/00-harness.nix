{
  inputs,
  lib,
  flake-parts-lib,
  ...
}:
{
  options.perSystem = flake-parts-lib.mkPerSystemOption (
    { pkgs, ... }: {
      options.harness = {
        mkShell = lib.mkOption {
          type = lib.types.functionTo lib.types.package;
          default = pkgs.mkShellNoCC;
          description = "Shell builder function for devShells.default.";
        };

        packages = lib.mkOption {
          type = lib.types.listOf lib.types.package;
          default = [ ];
          description = "Packages added to devShells.default.";
        };

        nativeBuildInputs = lib.mkOption {
          type = lib.types.listOf lib.types.package;
          default = [ ];
          description = "Native build inputs added to devShells.default.";
        };

        buildInputs = lib.mkOption {
          type = lib.types.listOf lib.types.package;
          default = [ ];
          description = "Build inputs added to devShells.default.";
        };

        env = lib.mkOption {
          type = lib.types.attrsOf lib.types.str;
          default = { };
          description = "Environment variables exported in devShells.default.";
        };

        shellHook = lib.mkOption {
          type = lib.types.lines;
          default = "";
          description = "Shell hook fragments concatenated in devShells.default.";
        };

        hardeningDisable = lib.mkOption {
          type = lib.types.listOf lib.types.str;
          default = [ ];
          description = "Hardening flags disabled in devShells.default.";
        };
      };
    }
  );

  config.perSystem = { config, pkgs, ... }: {
    treefmt = {
      projectRootFile = "flake.nix";

      settings.global.excludes = [
        ".copier-answers*.yml"
        ".direnv/**"
        ".git/**"
        ".githooks/**"
        "coverage.out"
        "flake.lock"
        "lefthook.yml"
        "scripts/new-worktree.sh"
        "scripts/verify.sh"
        "*.sarif"
        "*.cdx.json"
      ];

      programs = {
        nixfmt = {
          enable = true;
          strict = true;
        };

        shfmt = {
          enable = true;
          indent_size = 2;
          simplify = true;
        };

        taplo.enable = true;
      };
    };

    harness = {
      packages = [
        pkgs.actionlint
        pkgs.betterleaks
        pkgs.check-jsonschema
        pkgs.conftest
        pkgs.deadnix
        pkgs.flake-checker
        pkgs.jq
        pkgs.lefthook
        pkgs.nixf
        pkgs.nixfmt
        pkgs.semgrep
        pkgs.shellcheck
        pkgs.shfmt
        pkgs.statix
        pkgs.taplo
        pkgs.trivy
        pkgs.yamllint
        pkgs.zizmor
      ];

      env = {
        LC_ALL = "C.UTF-8";
        LANG = "C.UTF-8";
      };

      shellHook = ''
        (
          if [ -e .git ] && command -v git >/dev/null 2>&1; then
            if [ -f lefthook.yml ] && command -v lefthook >/dev/null 2>&1; then
              lefthook install >/dev/null 2>&1 || true
            fi

            if [ -d .gitignore.d ]; then
              exclude_file="$(git rev-parse --git-path info/exclude 2>/dev/null || echo .git/info/exclude)"
              mkdir -p "$(dirname "$exclude_file")"
              touch "$exclude_file"
              start_marker="# >>> harness-gitignore.d (managed, do not edit) >>>"
              end_marker="# <<< harness-gitignore.d <<<"
              tmp_exclude="$(mktemp)"
              awk -v s="$start_marker" -v e="$end_marker" '
                $0 == s { skip = 1; next }
                $0 == e { skip = 0; next }
                !skip { print }
              ' "$exclude_file" >"$tmp_exclude"
              {
                printf '%s\n' "$start_marker"
                for ignore_file in .gitignore.d/*.ignore; do
                  if [ -f "$ignore_file" ]; then
                    printf '# source: %s\n' "$ignore_file"
                    cat "$ignore_file"
                    printf '\n'
                  fi
                done
                printf '%s\n' "$end_marker"
              } >>"$tmp_exclude"
              if ! cmp -s "$tmp_exclude" "$exclude_file"; then
                mv "$tmp_exclude" "$exclude_file"
              else
                rm -f "$tmp_exclude"
              fi
            fi
          fi
        )
      '';
    };

    devShells.default = config.harness.mkShell {
      inherit (config.harness)
        packages
        nativeBuildInputs
        buildInputs
        env
        shellHook
        hardeningDisable
        ;
    };

    checks = {
      statix = pkgs.runCommand "check-statix" { } ''
        ${pkgs.statix}/bin/statix check ${inputs.self}
        touch "$out"
      '';

      deadnix = pkgs.runCommand "check-deadnix" { } ''
        ${pkgs.deadnix}/bin/deadnix --fail ${inputs.self}
        touch "$out"
      '';

      nixf-tidy =
        pkgs.runCommand "check-nixf-tidy"
          {
            nativeBuildInputs = [
              pkgs.jq
              pkgs.nixf
            ];
          }
          ''
            cd ${inputs.self}
            bash ./scripts/check-nixf.sh
            touch "$out"
          '';
    };
  };
}
