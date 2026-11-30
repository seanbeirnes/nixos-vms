# Nixpkgs overlay adding `pkgs.unstable` (nixos-unstable), built for the host's system, and this
# repo's own packages.
{ nixpkgs-unstable }:
final: _prev: {
  unstable = import nixpkgs-unstable {
    inherit (final.stdenv.hostPlatform) system;
    config.allowUnfree = true;
  };

  # Uses the same herdr as hnew, so hagent's client and hnew's server are one version.
  hagent = final.callPackage ../pkgs/hagent/package.nix { herdr = final.unstable.herdr; };
}
