package registry

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/withheld"

	"github.com/corbulo-ai/scrinia/internal/catalog/shell"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/shellscript"
)

// TestShellOptions: the values a script gives the options of catalog/shell are not stored (_ stands for one), beside options of
// the same letters that say something else. The values are made up here.
func TestShellOptions(t *testing.T) {
	t.Parallel()
	f, err := shellscript.New(shell.Options)
	require.NoError(t, err)
	for text, want := range map[string]string{
		`run --password abc`: `run --password _`,
		`run --token=abc x`:  `run --token=_ x`,
		`run --secret abc --api-key abc --private-key abc`: `run --secret _ --api-key _ --private-key _`,
		`curl -u me:abc x`:                                                   `curl -u _ x`,
		`curl -ume:abc x`:                                                    `curl -u_ x`,
		`curl -sSu me:abc x`:                                                 `curl -sSu _ x`,
		`curl --user "me:$PW" x`:                                             `curl --user "_""$PW" x`,
		`curl --user=me:abc x`:                                               `curl --user=_ x`,
		`curl -U me:abc --proxy-user me:abc x`:                               `curl -U _ --proxy-user _ x`,
		`curl --pass abc --oauth2-bearer abc x`:                              `curl --pass _ --oauth2-bearer _ x`,
		`/usr/bin/curl -u me:abc x`:                                          `/usr/bin/curl -u _ x`,
		`sudo -E curl -u me:abc x`:                                           `sudo -E curl -u _ x`,
		`wget -u me --user=me --password=abc x`:                              `wget -u _ --user=_ --password=_ x`,
		`wget --http-user me --http-password abc x`:                          `wget --http-user _ --http-password _ x`,
		`mysql -uroot -pabc db`:                                              `mysql -uroot -p_ db`,
		`mysqldump --password=abc db`:                                        `mysqldump --password=_ db`,
		`mysqladmin -u root --password abc ping`:                             `mysqladmin -u root --password _ ping`,
		`docker exec db mysql -uroot -p"abc" -e "SELECT 1"`:                  `docker exec db mysql -uroot -p"_" -e "SELECT 1"`,
		`sh -c "mysql -uroot -pabc db"`:                                      `sh -c "mysql -uroot -p""_"`,
		`ssh h 'cd /x; curl -u me:abc x'`:                                    `ssh h "cd /x; curl -u ""_"`,
		`sshpass -p abc ssh -p 22 h`:                                         `sshpass -p _ ssh -p 22 h`,
		`sshpass -pabc ssh h`:                                                `sshpass -p_ ssh h`,
		`docker login -u me -p abc h`:                                        `docker login -u me -p _ h`,
		`podman login --password abc h`:                                      `podman login --password _ h`,
		`helm registry login h -u me -p abc`:                                 `helm registry login h -u me -p _`,
		`redis-cli -h h -a abc ping`:                                         `redis-cli -h h -a _ ping`,
		`redis-cli --pass abc ping`:                                          `redis-cli --pass _ ping`,
		`forge script a --private-key 0xabc --password abc`:                  `forge script a --private-key _ --password _`,
		`forge verify-contract --etherscan-api-key abc a`:                    `forge verify-contract --etherscan-api-key _ a`,
		`forge create a --verifier-api-key abc`:                              `forge create a --verifier-api-key _`,
		`cast wallet address --mnemonic "a b c"`:                             `cast wallet address --mnemonic "_"`,
		`cast wallet import a --unsafe-password abc`:                         `cast wallet import a --unsafe-password _`,
		`openssl rsa -passin pass:abc -passout pass:$PW`:                     `openssl rsa -passin pass:_ -passout pass:$PW`,
		`openssl enc -pass pass:abc -k abc -K 00ff`:                          `openssl enc -pass pass:_ -k _ -K _`,
		`PGPASSWORD=abc psql -U me -p 5432`:                                  `PGPASSWORD=_ psql -U me -p 5432`,
		`redis-server --requirepass abc`:                                     `redis-server --requirepass _`,
		`keytool -storepass abc -keypass abc`:                                `keytool -storepass _ -keypass _`,
		`AUTHTOKEN=abc MONKEY=abc run --bypass abc`:                          `AUTHTOKEN=_ MONKEY=abc run --bypass abc`,
		`run "Bearer abc" 'Basic abc'`:                                       `run "Bearer ""_" "Basic ""_"`,
		`echo "password: abc" >f`:                                            `echo "password: ""_" >f`,
		`printf 'user: me\npassword: abc\n' >f`:                              `printf "user: me\\npassword: ""_" >f`,
		"cat >f <<X\npassword: abc\nX\n":                                     "cat >f <<X\n\nX",
		`echo "me:abc" | chpasswd`:                                           `echo "me:""_" | chpasswd`,
		`echo me:abc | sudo chpasswd -e`:                                     `echo me:_ | sudo chpasswd -e`,
		`printf '%s\n' me:abc you:$PW | chpasswd`:                            `printf '%s\n' me:_ you:$PW | chpasswd`,
		`chpasswd <<<"me:abc"`:                                               `chpasswd <<<"me:""_"`,
		`{ echo me:abc; echo you:abc; } | chpasswd`:                          `{ echo me:_; echo you:_; } | chpasswd`,
		`sh -c "echo me:abc | chpasswd"`:                                     `sh -c "echo me:""_"`,
		`echo machine h login me password abc >f`:                            `echo machine h login me password _ >f`,
		`echo "machine h login me password abc" >f`:                          `echo "machine h login me password ""_" >f`,
		`printf "machine h\nlogin me\npassword abc\n" >f`:                    `printf "machine h\\nlogin me\\npassword ""_" >f`,
		`echo abc | docker login -u me --password-stdin h`:                   `echo _ | docker login -u me --password-stdin h`,
		`echo -n "abc" | docker login --password-stdin h >f`:                 `echo -n "_" | docker login --password-stdin h >f`,
		`printf '%s\n' abc | sudo -kS docker ps`:                             `printf '%s\n' _ | sudo -kS docker ps`,
		`{ echo abc; echo def; } | gh secret set A`:                          `{ echo _; echo _; } | gh secret set A`,
		`gh auth login --with-token <<<"abc"`:                                `gh auth login --with-token <<<"_"`,
		`echo "$(echo abc)" | cat | gh auth login --with-token`:              `echo "$(echo _)" | cat | gh auth login --with-token`,
		`gh secret set A --body abc`:                                         `gh secret set A --body _`,
		`cargo login --registry mine abc`:                                    `cargo login --registry mine _`,
		`vault login abc`:                                                    `vault login _`,
		`aws configure set --profile p aws_secret_access_key abc`:            `aws configure set --profile p aws_secret_access_key _`,
		`npm config set //h/:_authToken abc`:                                 `npm config set //h/:_authToken _`,
		`poetry config pypi-token.pypi abc`:                                  `poetry config pypi-token.pypi _`,
		`kubectl create secret generic s --from-literal=a=abc --namespace n`: `kubectl create secret generic s --from-literal=a=_ --namespace n`,
		`twine upload -u me -p abc d/x`:                                      `twine upload -u me -p _ d/x`,
		// what stays: it says where the value is, or is no secret's option
		`echo "$T" | docker login -u me --password-stdin h`:   `echo "$T" | docker login -u me --password-stdin h`,
		`printf '%s' "$T" | sudo -S a`:                        `printf '%s' "$T" | sudo -S a`,
		`echo abc | docker login h; echo def | cat`:           `echo abc | docker login h; echo def | cat`,
		`docker login --password-stdin h; echo abc`:           `docker login --password-stdin h; echo abc`,
		`echo abc | sudo tee f`:                               `echo abc | sudo tee f`,
		`cargo login; cargo login <f`:                         `cargo login; cargo login <f`,
		`aws configure set region abc`:                        `aws configure set region abc`,
		`aws configure set aws_secret_access_key $K`:          `aws configure set aws_secret_access_key $K`,
		`npm config set registry abc; npm run set abc`:        `npm config set registry abc; npm run set abc`,
		`gh secret set A <f`:                                  `gh secret set A <f`,
		`curl -u "$ME:$PW" -H "Authorization: Bearer $T" x`:   `curl -u "$ME:$PW" -H "Authorization: Bearer $T" x`,
		`mysql -p"$PW" db; mysql -p db; mysql -P 3306`:        `mysql -p"$PW" db; mysql -p db; mysql -P 3306`,
		`mysql -h db --port=3306 -e "SELECT 1" --protocol a`:  `mysql -h db --port=3306 -e "SELECT 1" --protocol a`,
		`sshpass -p "$(cat f)" ssh -p 22 h`:                   `sshpass -p "$(cat f)" ssh -p 22 h`,
		`sshpass -e ssh -p 22 h`:                              `sshpass -e ssh -p 22 h`,
		`docker login -u me --password-stdin h`:               `docker login -u me --password-stdin h`,
		`openssl rsa -passin env:PW -passout file:pw`:         `openssl rsa -passin env:PW -passout file:pw`,
		`forge script a --private-key $KEY --broadcast`:       `forge script a --private-key $KEY --broadcast`,
		`echo "password: $PW" >f`:                             `echo "password: $PW" >f`,
		`echo "curl -u <user:password> x"`:                    `echo "curl -u <user:password> x"`,
		`echo "$ME:$PW" | chpasswd; echo "me:$PW" | chpasswd`: `echo "$ME:$PW" | chpasswd; echo "me:$PW" | chpasswd`,
		`echo me:abc | cat; echo b | chpasswd`:                `echo me:abc | cat; echo b | chpasswd`,
		`echo machine h login me password $PW`:                `echo machine h login me password $PW`,
		`echo the password is long`:                           `echo the password is long`,
		`mkdir -p dir`:                                        `mkdir -p dir`,
		`ssh -p 22 h`:                                         `ssh -p 22 h`,
		`docker run -p 80:80 x`:                               `docker run -p 80:80 x`,
		`docker run --name mysql -p3306:3306 mysql:8`:         `docker run --name mysql -p3306:3306 mysql:8`,
		`docker run -u 1000:1000 -p 80:80 x`:                  `docker run -u 1000:1000 -p 80:80 x`,
		`curl -X POST -o user -sSf x | tar -xu me`:            `curl -X POST -o user -sSf x | tar -xu me`,
		`id -u root; git push -u origin a; ls -a b`:           `id -u root; git push -u origin a; ls -a b`,
		`openssl req -key ./ca.key -out k`:                    `openssl req -key ./ca.key -out k`,
	} {
		file, err := f.Read(lang.File{}, []byte(text))
		require.NoError(t, err)
		commands, _ := file.Docs[0].Root.Member("commands")
		require.Len(t, commands.Members, 1, text)
		require.Equal(t, want, strings.TrimSuffix(strings.NewReplacer(withheld.Unpublished, "_", withheld.Mark, "_").Replace(commands.Members[0].Text), "\n"), text)
	}
}
