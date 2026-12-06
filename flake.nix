{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-parts.url = "github:hercules-ci/flake-parts";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    inputs@{
      nixpkgs,
      flake-parts,
      flake-utils,
      ...
    }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      systems = flake-utils.lib.defaultSystems;

      perSystem =
        { pkgs, ... }:
        let
          runtimeDeps = [ ];
          nihongoPkg = pkgs.buildGoModule {
            pname = "nihongo";
            version = "1.2.0";
            src = pkgs.lib.cleanSource ./.;
            vendorHash = "sha256-j6zMVJkzNK+s07SowF3FVt5DwgnQPWctZtpljRBGi50=";

            buildInputs = runtimeDeps;
            nativeBuildInputs = [
              pkgs.go
              pkgs.makeWrapper
            ]
            ++ runtimeDeps;
            nativeCheckInputs = [
              pkgs.go
              pkgs.makeWrapper
            ]
            ++ runtimeDeps;

            buildPhase = ''
              go build -o nihongo .
            '';

            installPhase = ''
              install -Dm755 nihongo $out/bin/nihongo
              wrapProgram $out/bin/nihongo --prefix PATH : ${pkgs.lib.makeBinPath runtimeDeps}
            '';
          };
          mpvNihongo = pkgs.mpvScripts.buildLua {
            pname = "mpv-nihongo";
            inherit (nihongoPkg) version src;
            scriptPath = "mpv/nihongo.lua";
            postPatch = ''
              substituteInPlace mpv/nihongo.lua \
                --replace-fail 'binary = "nihongo"' 'binary = "${nihongoPkg}/bin/nihongo"'
            '';
          };
        in
        {
          packages.default = nihongoPkg;
          packages.mpv-nihongo = mpvNihongo;

          devShells.default = pkgs.mkShell {
            buildInputs = [ pkgs.go ] ++ runtimeDeps;
          };

          apps.default = flake-utils.lib.mkApp {
            drv = nihongoPkg;
          };
        };
    };
}
