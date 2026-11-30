# hagent: creates coding-agent projects under ~/agents, each agent's files next to its own git
# worktree, and opens those agents in herdr. Takes herdr as an argument so it always matches the
# herdr server that hnew starts.
{
  lib,
  buildGoModule,
  makeWrapper,
  runCommand,
  go,
  go-tools,
  git,
  herdr,
}:
let
  src = ./.;
in
buildGoModule {
  pname = "hagent";
  version = "0.1.0";
  inherit src;
  # go.mod has no dependencies, so there's nothing to vendor.
  vendorHash = null;

  nativeBuildInputs = [ makeWrapper ];
  # The tests run real git against throwaway repos.
  nativeCheckInputs = [ git ];

  postInstall = ''
    wrapProgram $out/bin/hagent --prefix PATH : ${
      lib.makeBinPath [
        git
        herdr
      ]
    }
  '';

  passthru.tests.lint =
    runCommand "hagent-lint"
      {
        nativeBuildInputs = [
          go
          go-tools
        ];
      }
      ''
        cp -r ${src} src
        chmod -R u+w src
        cd src
        export HOME=$TMPDIR GOCACHE=$TMPDIR/go-cache XDG_CACHE_HOME=$TMPDIR/cache GOTOOLCHAIN=local GOPROXY=off
        unformatted=$(gofmt -l .)
        if [ -n "$unformatted" ]; then
          echo "gofmt would change: $unformatted" >&2
          exit 1
        fi
        go vet ./...
        staticcheck ./...
        touch $out
      '';

  meta = {
    description = "Create coding-agent projects with per-agent worktrees and open them in herdr";
    mainProgram = "hagent";
  };
}
