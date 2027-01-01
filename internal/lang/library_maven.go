package lang

// MavenEcosystem is the ecosystem of a Java library: its module is "group:artifact", and what is held of it are the class files of its jar
// (MavenClasses). MavenPomEcosystem is that of a pom alone (MavenPom), which says what a library needs itself and what versions a list of
// them has; of one that no folder has, the held directory has no file but HeldVerified.
const (
	MavenEcosystem    = "maven"
	MavenPomEcosystem = "maven-pom"
)

// MavenFolderHash is the hash of a version for which the program's files state none, as a pom never does: what is held is then what the
// Maven or Gradle folder of this machine has.
const MavenFolderHash = "of-the-folder"

// MavenAnyVersion stands for the version of an artifact that no file which is there states: of the pom that is held under it nothing is there
// but the version it names, the newest whose jar a folder of this machine has.
const MavenAnyVersion = "any-that-is-here"

// The files of a held version: a zip with class files and nothing else, and the pom.
const (
	MavenClasses = "classes.jar"
	MavenPom     = "pom.xml"
)

// MaxClassVersion is the newest class file read: Java 21's (JVMS 4.1), the release of the compiler that reads them.
const MaxClassVersion = 65
