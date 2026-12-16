{
  description = "lfed, the Linux Foundation Education platform CLI";

  inputs.nixpkgs.url = "github:nixos/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = lib.genAttrs systems;
      # scripts/create-release.sh cli writes the release version to VERSION.
      version = lib.fileContents ./VERSION;
      src = lib.fileset.toSource {
        root = ./.;
        fileset = lib.fileset.unions [
          ./go.mod
          ./go.sum
          ./cmd
          ./internal
          ./sdk
        ];
      };
      args = { inherit src version; };
    in
    {
      overlays.default = final: _prev: {
        lfed = final.callPackage ./nix/lfed.nix args;
      };

      packages = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          lfed = pkgs.callPackage ./nix/lfed.nix args;
        in
        {
          inherit lfed;
          default = lfed;
        });

      # `nix flake check` builds packages.* automatically and runs these tests.
      checks = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          lfed = self.packages.${system}.lfed;
        in
        {
          version = pkgs.testers.testVersion {
            package = lfed;
          };

          no-self-update = pkgs.runCommand "lfed-no-self-update" { } ''
            set +e
            output=$(${lib.getExe lfed} update --dry-run 2>&1)
            rc=$?
            set -e
            if [ "$rc" -ne 5 ]; then
              echo "expected exit 5, got $rc: $output" >&2
              exit 1
            fi
            case "$output" in
              *LFED_NO_SELF_UPDATE*) ;;
              *) echo "expected LFED_NO_SELF_UPDATE in output, got: $output" >&2; exit 1 ;;
            esac
            touch "$out"
          '';
        });
    };
}
