package composefork

const appName = "composefork"
const projectLabel = "com.github.alex-brook.composefork.project"
const dirLabel = "com.github.alex-brook.composefork.dir"
const systemImageName = "composefork/system"

// Where Docker Desktop and Homebrew on Apple silicon install buildx, which only a
// user's ~/.docker config points the docker CLI at. The docker CLI already searches
// Homebrew's Intel prefix, /usr/local/lib/docker/cli-plugins
var buildxDirs = []string{
	"/Applications/Docker.app/Contents/Resources/cli-plugins",
	"/opt/homebrew/lib/docker/cli-plugins",
}
