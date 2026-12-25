{ inputs, ... }: {
  perSystem = { config, pkgs, ... }: {
    harness.packages = [ pkgs.binutils ];

    checks = {
      open-composer-build = config.packages.default;

      webui-no-js = pkgs.runCommand "check-webui-no-js" { } ''
        if find ${inputs.self}/internal/webui -type f \( -name '*.js' -o -name '*.mjs' -o -name '*.cjs' -o -name '*.ts' \) | grep -q .; then
          echo "JavaScript or TypeScript files are forbidden under internal/webui" >&2
          exit 1
        fi
        touch "$out"
      '';
    };
  };
}
