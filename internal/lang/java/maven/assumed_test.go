package maven

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// TestResolve_versionNotHere: a library whose version only a list states that is not there is read in the version that the folders of the
// machine have, and that is said. One that they have not is named too: none is left out without a word. A version that is stated stays.
func TestResolve_versionNotHere(t *testing.T) {
	files := map[string][]byte{"pom.xml": []byte(`<project><groupId>p</groupId><artifactId>a</artifactId><version>1</version>
<dependencyManagement><dependencies><dependency><groupId>private</groupId><artifactId>bom</artifactId><version>3</version><type>pom</type><scope>import</scope></dependency></dependencies></dependencyManagement>
<dependencies>
 <dependency><groupId>org.h</groupId><artifactId>here</artifactId></dependency>
 <dependency><groupId>org.h</groupId><artifactId>stated</artifactId><version>1</version></dependency>
 <dependency><groupId>private</groupId><artifactId>nowhere</artifactId></dependency>
</dependencies></project>`)}
	poms := map[string]string{"org.h:stated:1": leafOf("org.h", "stated", "1")}
	r := Resolve(files, repository(poms))
	require.Contains(t, r.Need, Coord{"org.h", "here", lang.MavenAnyVersion})
	poms["org.h:here:"+lang.MavenAnyVersion] = leafOf("org.h", "here", "2.1")
	r = Resolve(files, repository(poms))
	require.Equal(t, []Coord{{"org.h", "here", "2.1"}}, r.Need)
	poms["org.h:here:2.1"] = leafOf("org.h", "here", "2.1")
	r = Resolve(files, repository(poms))
	require.Empty(t, r.Need)
	require.Equal(t, []string{"org.h:here:2.1", "org.h:stated:1"}, names(r))
	require.Contains(t, why(r), "org.h:here: no file that is here states its version: 2.1 is assumed, the newest in the Maven and Gradle folders of this machine\n")
	require.Contains(t, why(r), "private:nowhere: no file that is here states its version, and no Maven or Gradle folder on this machine has it\n")
	require.NotContains(t, why(r), "stated:")
}
