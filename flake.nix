{
  description = "lfed, the Linux Foundation Education platform CLI";

  inputs.nixpkgs.url = "github:nixos/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
      # The version is the first heading in CHANGELOG.md. The release
      # commit writes it. Tag commits and goreleaser use the same value.
      version = builtins.head (builtins.elemAt
        (builtins.split "## \\[([0-9][0-9A-Za-z.+-]*)" (builtins.readFile ./CHANGELOG.md)) 1);
      args = { src = self; inherit version; };
    in
    {
      overlays.default = final: _prev: {
        lfed = final.callPackage ./nix/lfed.nix args;
      };

      packages = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system}; in
        rec {
          lfed = pkgs.callPackage ./nix/lfed.nix args;
          default = lfed;
        });

      # `nix flake check` builds the package. pr.yml runs it.
      checks = forAllSystems (system: {
        build = self.packages.${system}.lfed;
      });
    };
}
