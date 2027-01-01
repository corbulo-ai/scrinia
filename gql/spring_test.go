package gql_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// springPrograms: routes puts the routes, listeners and their inputs in every way they are written; rules what stands in front of them.
var springPrograms = map[string]map[string]string{
	"routes": {
		"src/main/java/m/Base.java": `package m;
import org.springframework.web.bind.annotation.*;
public interface Base {
  String ROOT = "/api";
  @GetMapping("/of/{id}") String of(@PathVariable String id);
}
`,
		"src/main/java/m/AdminOnly.java": `package m;
import org.springframework.security.access.prepost.PreAuthorize;
@PreAuthorize("hasRole('ADMIN')") public @interface AdminOnly {}
`,
		"src/main/java/m/A.java": `package m;
import java.util.List;
import org.springframework.web.bind.annotation.*;
import org.springframework.security.access.prepost.PreAuthorize;
@RestController
@RequestMapping(Base.ROOT + "/v1/")
public class A implements Base {
  static final String KEY = "the-id";
  @Override public String of(String id) { return id; }
  @PostMapping("{the-id}") @PreAuthorize("hasRole('USER')")
  public String post(@PathVariable(KEY) final String id, @RequestBody Body body, @RequestHeader(value = "x-t", required = false) String t, int page) { return id + body.text + t; }
  @RequestMapping(path = {"a", "/b"}, method = {RequestMethod.PUT, RequestMethod.DELETE}, consumes = "text/plain") public void two() {}
  @RequestMapping("any") public void any() {}
  @AdminOnly @PatchMapping public void none() {}
  @DeleteMapping("${app.path}/x") public void prop() {}
  public void helper() {}
}
`,
		"src/main/java/m/Body.java": `package m;
public class Body { public String text; }
`,
		"src/main/java/m/Client.java": `package m;
import org.springframework.web.bind.annotation.*;
@org.springframework.cloud.openfeign.FeignClient("x") public interface Client { @GetMapping("/not-a-route") String get(); }
`,
		"src/main/java/m/Q.java": `package m;
import org.springframework.jms.annotation.JmsListener;
import org.springframework.kafka.annotation.KafkaListener;
import org.springframework.amqp.rabbit.annotation.*;
import org.springframework.messaging.handler.annotation.*;
import org.springframework.stereotype.Component;
@Component public class Q {
  @JmsListener(destination = "queue-" + "${nodeID}", concurrency = "2") public void jms(String message) { System.out.println(message); }
  @KafkaListener(topics = {"t1", "t2"}) public void kafka(@Payload Body body, @Header("k") String key) {}
  @RabbitListener(queues = "q1") void rabbit(Body b) {}
}
`,
	},
	"rules": {
		"src/main/java/m/Base.java": `package m;
import org.springframework.web.bind.annotation.*;
public interface Base {
  String ROOT = "/api";
  @GetMapping("/of/{id}") String of(@PathVariable String id);
}
`,
		"src/main/java/m/A.java": `package m;
import java.util.List;
import org.springframework.web.bind.annotation.*;
import org.springframework.security.access.prepost.PreAuthorize;
@RestController
@RequestMapping(Base.ROOT + "/v1/")
public class A implements Base {
  static final String KEY = "the-id";
  @Override public String of(String id) { return id; }
  @PostMapping("{the-id}") @PreAuthorize("hasRole('USER')")
  public String post(@PathVariable(KEY) final String id, @RequestBody Body body, @RequestHeader(value = "x-t", required = false) String t, int page) { return id + body.text + t; }
  @RequestMapping(path = {"a", "/b"}, method = {RequestMethod.PUT, RequestMethod.DELETE}, consumes = "text/plain") public void two() {}
  @RequestMapping("any") public void any() {}
  @AdminOnly @PatchMapping public void none() {}
  @DeleteMapping("${app.path}/x") public void prop() {}
  public void helper() {}
}
`,
		"src/main/java/m/Body.java": `package m;
public class Body { public String text; }
`,
		"src/main/java/m/Sec.java": `package m;
import jakarta.servlet.*;
import org.springframework.context.annotation.*;
import org.springframework.security.config.annotation.web.builders.HttpSecurity;
import org.springframework.security.config.annotation.method.configuration.EnableMethodSecurity;
import org.springframework.security.web.SecurityFilterChain;
import org.springframework.security.web.authentication.UsernamePasswordAuthenticationFilter;
import org.springframework.http.HttpMethod;
@Configuration @EnableMethodSecurity public class Sec {
  private static final String[] OPEN = {"/health", "/api/v1/any"};
  private final Jwt jwt;
  Sec(Jwt jwt) { this.jwt = jwt; }
  @Bean SecurityFilterChain chain(HttpSecurity http) throws Exception {
    http.csrf(c -> c.disable())
        .authorizeHttpRequests(auth -> auth
            .requestMatchers(OPEN).permitAll()
            .requestMatchers(HttpMethod.PUT, "/api/v1/a").hasRole("ADMIN")
            .requestMatchers("/api/v1/of/**").authenticated()
            .anyRequest().denyAll())
        .addFilterBefore(jwt, UsernamePasswordAuthenticationFilter.class);
    return http.build();
  }
}
`,
		"src/main/java/m/Jwt.java": `package m;
import jakarta.servlet.*;
import jakarta.servlet.http.*;
import org.springframework.stereotype.Component;
import org.springframework.web.filter.OncePerRequestFilter;
@Component public class Jwt extends OncePerRequestFilter {
  @Override protected void doFilterInternal(HttpServletRequest req, HttpServletResponse res, FilterChain chain) throws ServletException, java.io.IOException {
    if (req.getHeader("Authorization") == null) { res.sendError(401); return; }
    chain.doFilter(req, res);
  }
}
`,
		"src/main/java/m/Log.java": `package m;
import jakarta.servlet.*;
import org.springframework.stereotype.Component;
@Component public class Log implements Filter {
  @Override public void doFilter(ServletRequest req, ServletResponse res, FilterChain chain) throws ServletException, java.io.IOException {
    System.out.println(req);
    chain.doFilter(req, res);
  }
}
`,
		"src/main/java/m/Web.java": `package m;
import org.springframework.context.annotation.Configuration;
import org.springframework.web.servlet.HandlerInterceptor;
import org.springframework.web.servlet.config.annotation.*;
import jakarta.servlet.http.*;
@Configuration public class Web implements WebMvcConfigurer {
  @Override public void addInterceptors(InterceptorRegistry r) { r.addInterceptor(new Tenant()).addPathPatterns("/api/v1/of/**"); r.addInterceptor(new Tenant()).excludePathPatterns("/api/v1/any"); }
  static class Tenant implements HandlerInterceptor {
    @Override public boolean preHandle(HttpServletRequest req, HttpServletResponse res, Object h) { return req.getHeader("t") != null; }
  }
}
`,
	},
}

// Spring's routes are its annotations, read without its libraries: the class's path before the method's, arrays, constants, what an
// interface declares for its class, a composed annotation. A client's interface with the same annotations serves nothing.
func TestSpringRoutes(t *testing.T) {
	h := heldfixture.HoldJava(t, springPrograms["routes"])
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Rows []struct {
				Method, Path string
				Handler      *struct{ Name string }
				Inputs       []struct {
					Position     int
					Source, Name string
				}
				Options []string
			}
		}
		Entries struct {
			Rows []struct {
				Kind, Path string
				Handler    *struct{ Name string }
			}
		}
		Param struct {
			Rows []struct {
				Ops struct {
					Rows []struct {
						Origins struct{ Rows []struct{ Input string } }
					}
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { rows(first: 50) { method path handler { name } inputs { position source name } options } }
		entries(kind: [Consumer]) { rows { kind path handler { name } } }
		param: functions(named: "m.Q.jms") { rows { ops(op: [Param]) { rows { origins { rows { input } } } } } } }`, &v)
	var routes, entries, inputs []string
	for _, r := range v.Routes.Rows {
		require.NotNil(t, r.Handler, r.Path)
		s := r.Method + " " + r.Path + " " + r.Handler.Name[strings.LastIndexByte(r.Handler.Name, '.')+1:]
		for _, in := range r.Inputs {
			s += fmt.Sprintf(" %d:%s", in.Position, strings.TrimSuffix(in.Source+"="+in.Name, "="))
		}
		routes = append(routes, strings.TrimSpace(s+" "+strings.Join(r.Options, " ")))
	}
	for _, e := range v.Entries.Rows {
		entries = append(entries, e.Path+" "+e.Handler.Name[strings.LastIndexByte(e.Handler.Name, '.')+1:])
	}
	for _, o := range v.Param.Rows[0].Ops.Rows {
		for _, r := range o.Origins.Rows {
			if r.Input != "" {
				inputs = append(inputs, r.Input)
			}
		}
	}
	require.ElementsMatch(t, []string{
		"Get /api/v1/of/{id} of 0:Path=id",
		"Post /api/v1/{the-id} post 0:Path=the-id 1:Body 2:Header=x-t 3:Query=page",
		"Put /api/v1/a two consumes=text/plain", "Put /api/v1/b two consumes=text/plain",
		"Delete /api/v1/a two consumes=text/plain", "Delete /api/v1/b two consumes=text/plain",
		"Any /api/v1/any any", "Patch /api/v1 none", "Delete /api/v1/${app.path}/x prop",
	}, routes)
	require.ElementsMatch(t, []string{"queue-${nodeID} jms", "t1 kafka", "t2 kafka", "q1 rabbit"}, entries)
	require.Equal(t, []string{"Message"}, inputs)
}

// The rule of the security chain that decides a route, by the order of the rules, its path and its method; the filters of the chain,
// those the framework makes by itself, and the interceptors by their paths. A rule that may be the one is named, none is claimed.
func TestSpringFront(t *testing.T) {
	const filters, tenant = " Jwt.doFilterInternal! Jwt.java:8", " Web$Tenant.preHandle! Web.java:9"
	const log = " Log.doFilter"
	want := []string{
		"Get /api/v1/of/{id}:" + filters + " library authenticated! Sec.java:15" + log + tenant + tenant + " | complete",
		"Put /api/v1/a:" + filters + " library hasRole(ADMIN)! Sec.java:15" + log + tenant + " | complete",
		"Delete /api/v1/a:" + filters + " library denyAll! Sec.java:15" + log + tenant + " | complete",
		"Put /api/v1/b:" + filters + " library denyAll! Sec.java:15" + log + tenant + " | complete",
		"Delete /api/v1/b:" + filters + " library denyAll! Sec.java:15" + log + tenant + " | complete",
		"Patch /api/v1:" + filters + " library denyAll! Sec.java:15" + log + tenant + " | complete",
		"Any /api/v1/any:" + filters + " library permitAll" + log + " | complete",
		"Delete /api/v1/${app.path}/x:" + filters + log + tenant,
		"Post /api/v1/{the-id}:" + filters + log + " library org.springframework.security.access.prepost.PreAuthorize(hasRole('USER'))! A.java:10",
	}
	require.ElementsMatch(t, want, frontRows(t, heldfixture.HoldJava(t, springPrograms["rules"])))
	// no class turns the methods' checks on: one is no check that is known to be asked; and no chain: nothing is complete
	for _, r := range frontRows(t, heldfixture.HoldJava(t, springPrograms["routes"])) {
		require.NotContains(t, r, "complete")
		require.NotContains(t, r, "!")
	}
}

// What a class's annotations register is held by a function of the index's own. The program has no such function: it is in no list of
// functions, no count, no class of functions alike, and no caller of what the annotations register. Who asks for synthetic functions
// gets it. The constructor that the language adds runs, and stays.
func TestAnnotationsAreNoFunction(t *testing.T) {
	type names struct {
		Total int
		Rows  []struct{ Name string }
	}
	type owned struct {
		Rows []struct{ Owner struct{ Name string } }
	}
	h := heldfixture.HoldJava(t, map[string]string{
		"m/A.java": `package m;
import org.springframework.scheduling.annotation.Scheduled;
public class A { @Scheduled(fixedRate = 1) public void a() { B.help(); } }
`,
		"m/B.java": `package m;
import org.springframework.scheduling.annotation.Scheduled;
public class B { @Scheduled(fixedRate = 1) public void b() { help(); } static void help() {} void dead() {} }
`,
	})
	var v struct {
		Functions, Unreached, Made, Registering, Tests names
		Overview                                       struct{ Functions int }
		Files                                          struct {
			Rows []struct{ Functions names }
		}
		Similarities struct {
			Rows []struct{ Functions names }
		}
		Registered struct {
			Rows []struct {
				Callers           owned
				TransitiveCallers names
			}
		}
		Help struct {
			Rows []struct {
				Callers           owned
				TransitiveCallers names
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{
		functions { total rows(first: 50) { name } }
		unreached: functions(reached: false) { total rows { name } }
		made: functions(synthetic: true) { total rows { name } }
		registering: functions(calls: ["Scheduled"]) { total rows { name } }
		tests: functions(tests: true) { total rows(first: 50) { name } }
		overview { functions }
		files { rows { functions { total rows { name } } } }
		similarities { rows(first: 50) { functions { total rows { name } } } }
		registered: functions(named: "m.B.b") { rows { callers { rows { owner { name } } } transitiveCallers { total rows { name } } } }
		help: functions(named: "m.B.help") { rows { callers { rows { owner { name } } } transitiveCallers { total rows { name } } } } }`, &v)
	sorted := func(n names) []string {
		out := []string{}
		for _, r := range n.Rows {
			out = append(out, strings.TrimPrefix(r.Name, "java/program.m."))
		}
		require.Equal(t, n.Total, len(out))
		slices.Sort(out)
		return out
	}
	all := []string{"A.<init>", "A.a", "B.<init>", "B.b", "B.dead", "B.help"}
	require.Equal(t, all, sorted(v.Functions))
	require.Equal(t, all, sorted(v.Tests))
	require.Equal(t, len(all), v.Overview.Functions)
	require.Equal(t, []string{"B.dead"}, sorted(v.Unreached))
	require.Equal(t, []string{"A.<annotations>", "B.<annotations>"}, sorted(v.Made))
	require.Empty(t, v.Registering.Rows)
	var inFiles []string
	for _, f := range v.Files.Rows {
		inFiles = append(inFiles, sorted(f.Functions)...)
	}
	require.ElementsMatch(t, all, inFiles)
	for _, c := range v.Similarities.Rows {
		for _, n := range sorted(c.Functions) {
			require.NotContains(t, n, "<annotations>")
		}
	}
	require.Empty(t, v.Registered.Rows[0].Callers.Rows)
	require.Empty(t, v.Registered.Rows[0].TransitiveCallers.Rows)
	require.Len(t, v.Help.Rows[0].Callers.Rows, 2)
	require.Equal(t, []string{"A.a", "B.b"}, sorted(v.Help.Rows[0].TransitiveCallers))
}
