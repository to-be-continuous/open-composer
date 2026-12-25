{
  description = "Strict Go CLI project";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-parts.url = "github:hercules-ci/flake-parts";
    treefmt-nix = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{ flake-parts, ... }:
    let
      partsDir = ./nix/parts;
      partEntries = builtins.readDir partsDir;
      partNames = builtins.sort builtins.lessThan (
        builtins.filter (name: partEntries.${name} == "regular" && builtins.match ".*\\.nix" name != null) (
          builtins.attrNames partEntries
        )
      );
      partModules = map (name: partsDir + "/${name}") partNames;
    in
    flake-parts.lib.mkFlake { inherit inputs; } {
      imports = [ inputs.treefmt-nix.flakeModule ] ++ partModules;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
    };
}
