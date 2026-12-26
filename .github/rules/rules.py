"""Takes out one rule at a time, and says whether a test notices."""
import re, subprocess, sys
C = "Customer|Shared|TheProviderIs|TheDirectoryOfTheHouse|ComesToWork|WhatIsNotThere|OfTheTeam|Archived|AnAgentOfTheTeam|TheHouse|Trail|EachRule|WhoseItIs"
ONLY = [0, 2, 5, 9, 11, 13, 17, 19, 24, 29, 46, 47]
P, U = "permissions/permissions.go", "customers/customers.go"
RULES = [
 (P, "(!p.restricted[of] && !p.external || p.granted[of] >= level)", "(!p.restricted[of] || p.granted[of] >= level)"),
 (P, "return !p.closed[of] && (", "return ("),
 (P, "OR customer_id IS NOT NULL OR EXISTS (SELECT 1 FROM me)", "OR EXISTS (SELECT 1 FROM me)"),
 (P, "archived_at IS NOT NULL)\n				OR", "archived_at IS NOT NULL AND 1 = 0)\n				OR"),
 (P, "AND customer_id NOT IN (SELECT customer_id FROM mine)", "AND customer_id NOT IN (SELECT customer_id FROM mine) AND 1 = 0"),
 (P, "p.external, p.role = true, models.Viewer", "p.external = true"),
 (P, "p.external, p.role = true, models.Viewer", "p.role = models.Viewer"),
 (P, "WHEN mine.customer_part = 'team' THEN 'edit' ELSE 'view' END", "WHEN mine.customer_part = 'team' THEN 'view' ELSE 'view' END"),
 (P, 'one, only = "AND g.customer_id = ?", []any{customer}', "_ = customer"),
 (U, "found, err := Visible(ctx).WhereIn", "found, err := tenant.Query[models.Customer](ctx).WhereIn"),
 (U, 'if err := MustBeStaff(ctx, ids); err != nil {', 'if err := error(nil); err != nil {'),
 (U, 'refused = refused.WhereNotNull("archived_at")', '_ = refused'),
 (U, 'if err != nil || owner != nil && owner.ArchivedAt != nil {', 'if err != nil {'),
 (U, 'OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereIn("data_source_id", of("data_sources").Select("id")) })\n	}).Exists', 'OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereNull("id") })\n	}).Exists'),
 (U, 'if !isNew && !tenant.Role(ctx).Includes(models.Admin) {', 'if false {'),
 (U, 'c, err := Visible(ctx).WhereEq("ulid", ulid).First(ctx)', 'c, err := tenant.Query[models.Customer](ctx).WhereEq("ulid", ulid).First(ctx)'),
 (U, 'if c.ArchivedAt != nil && (from == nil || *from != c.ID) {', 'if false {'),
 (U, 'values["customer_id"], values["restricted"] = to, true', 'values["customer_id"] = to'),
 (U, 'return refuse("chosen", "exists", "This is not waiting.")', 'continue'),
 (U, 'return refuse("email", "staff", "This person is of the organization.")', '_ = c'),
 ("customers/shared.go", "if len(opened) == 0 || confirmed {", "if true {"),
 ("customers/shared.go", 'return nil, refuse("groupIds", "other_customer", "This is of another customer.")', "_ = kind"),
 ("customers/shared.go", 'if rule.Mode == "all" || slices', "if slices"),
 ("customers/shared.go", "g.User != nil && slices.Contains(group.Members, *g.User)", "false"),
 ("customers/shared.go", "if kind == models.CollectionSubject {", "if false {"),
 ("access/customer.go", "if !slices.Contains(ForCustomers, r.Route().Name) {", "if false {"),
 ("access/customer.go", "customers.Visible(ctx).WhereEq", "tenant.Query[models.Customer](ctx).WhereEq"),
 ("access/organization.go", "customers.OpenTo(user.ID)", 'db.Table("organizations").Select("id")'),
 ("access/rules.go", "!owner && !m.External && ", "!owner && "),
 ("access/agent.go", "if membership.External {", "if false {"),
 ("directory/directory.go", 'tenant.People(ctx).WhereEq("external", false).With("user")', 'tenant.People(ctx).With("user")'),
 ("directory/directory.go", 'WhereEq("external", false).WhereNe("provision_source"', 'WhereNe("provision_source"'),
 ("content/content.go", 'query = query.WhereNotNull("published_version_id")', "_ = query"),
 ("content/content.go", 'return query.WhereIn("id", []int64{})', "_ = query"),
 ("boards/draw.go", 'if board == "" && may.External() {', "if false {"),
 ("boards/draw.go", "if !may.External() {\n		return dashboard.Access{Studio: true}", "if true {\n		return dashboard.Access{Studio: true}"),
 ("boards/reading.go", "if request.Table == nil {\n		request.Table = FirstPage()", "if false {\n		request.Table = FirstPage()"),
 ("handlers/widgets/drawing.go", "if !request.Access.Studio {", "if false {"),
 ("handlers/members/members.go", 'people = people.WhereEq("external", false)', "_ = people"),
 ("handlers/members/members.go", "if membership.External {", "if false {"),
 ("handlers/members/members.go", "if err := customers.Leave(ctx, &user); err != nil {", "if err := error(nil); err != nil {"),
 ("handlers/groups/groups.go", "if err := customers.MustBeStaff(ctx, ids); err != nil {", "if err := error(nil); err != nil {"),
 ("handlers/grants/grants.go", 'if of.customer != nil && !data.Bool("restricted") {', "if false {"),
 ("handlers/grants/grants.go", "if err := customers.MustBeStaff(ctx, ids); err != nil {", "if err := error(nil); err != nil {"),
 ("outside/outside.go", "	} else if closed {", "	} else if closed && false {"),
 ("deliveries/subscriptions.go", "	} else if closed {", "	} else if closed && false {"),
 ("deliveries/alerts.go", "	} else if closed {", "	} else if closed && false {"),
 ("timelines/timelines.go", "			if customer != nil {", "			if customer != nil && false {"),
 ("exports/write.go", "if db.IsNotFound(err) { // it was", "if false { // it was"),
]
def main(part, of):
    survived = []
    for at, n in enumerate(ONLY):
        rule = RULES[n]
        if at % of != part: continue
        path, old, new = rule[:3]
        text = open(path).read(); times = text.count(old)
        if times == 0 or times > 1 and len(rule) < 4 and not path.startswith(("outside", "deliveries")):
            print("NOT FOUND" if times == 0 else f"{times} TIMES", path, repr(old)[:90]); survived.append(n); continue
        open(path, "w").write(text.replace(old, new) if len(rule) == 3 else text.replace(old, new, rule[3]))
        subprocess.run(["go", "run", "golang.org/x/tools/cmd/goimports@v0.40.0", "-w", path], capture_output=True)
        run = subprocess.run(["go", "test", "-failfast", "-vet=off", "-run", C, "./tests/feature"], capture_output=True, text=True)
        out = run.stdout + run.stderr
        built = "[build failed]" not in out and "[setup failed]" not in out
        print("SURVIVED" if run.returncode == 0 else "caught" if built else "BROKEN BUILD", n, path, repr(old)[:80], "->", repr(new)[:60], flush=True)
        if run.returncode == 0 or not built: survived.append(n); print(out[:600] if not built else "")
        else: print("   ", (re.findall(r"--- FAIL: (\S+)", out) or ["?"])[0])
        open(path, "w").write(text)
    sys.exit(bool(survived))
if __name__ == "__main__":
    if sys.argv[1] == "check":
        for r in RULES:
            k = open(r[0]).read().count(r[1])
            if k != 1: print(k, r[0], repr(r[1])[:100])
    else: main(int(sys.argv[1]), int(sys.argv[2]))
