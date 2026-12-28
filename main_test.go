package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintMissingLoopArgs(t *testing.T) {
	content := joinLines(
		"[ITEMDEF i_test]",
		"ON=@Create",
		"FOR",
		"ENDFOR",
		"WHILE",
		"ENDWHILE",
		"DORAND",
		"ENDDO",
		"DOSWITCH",
		"ENDDO",
		"FOROBJS",
		"ENDFOR",
		"[EOF]",
	)

	errs := lintFromContent(t, "missing_loop_args.scp", content)

	assertHasMessage(t, errs, "LOGIC: FOR missing expression")
	assertHasMessage(t, errs, "LOGIC: WHILE missing condition")
	assertHasMessage(t, errs, "LOGIC: DORAND missing line count")
	assertHasMessage(t, errs, "LOGIC: DOSWITCH missing line number")
	assertHasMessage(t, errs, "LOGIC: FOROBJS missing argument")
}

func TestLintLogicErrors(t *testing.T) {
	t.Run("ForRangeWithoutVar", func(t *testing.T) {
		content := joinLines(
			"[ITEMDEF i_ok]",
			"FOR 1 3",
			"ENDFOR",
			"[EOF]",
		)

		assertNoErrors(t, lintFromContent(t, "for_no_var.scp", content), "for range without var")
	})
}

func TestLintBlockErrors(t *testing.T) {
	t.Run("TriggerStartsNewBlock", func(t *testing.T) {
		content := joinLines(
			"[ITEMDEF i_test]",
			"ON=@Create",
			"IF <SRC.NPC>",
			"ON=@DropOn Char",
			"[EOF]",
		)

		errs := lintFromContent(t, "trigger_space.scp", content)

		assertHasMessage(t, errs, "BLOCK: unclosed 'IF' block before new trigger.")
	})
}

func TestLintCriticalErrors(t *testing.T) {
	t.Run("MissingEOF", func(t *testing.T) {
		content := joinLines(
			"[ITEMDEF i_test]",
			"ON=@Create",
			"IF 1",
			"ENDIF",
		)

		errs := lintFromContent(t, "missing_eof.scp", content)

		assertHasMessage(t, errs, "CRITICAL: missing [EOF] at end of file.")
	})

	t.Run("TextAfterEOF", func(t *testing.T) {
		content := joinLines(
			"[ITEMDEF i_test]",
			"[EOF] trailing",
		)

		errs := lintFromContent(t, "text_after_eof.scp", content)

		assertHasMessage(t, errs, "CRITICAL: text found after [EOF].")
	})
}

func TestLintReferenceErrors(t *testing.T) {
	t.Run("UndefinedReferences", func(t *testing.T) {
		itemContent := joinLines(
			"[DEFNAME items_test]",
			"random_candy { i_missing_item 1 }",
			"[EOF]",
		)

		itemErrs := lintFromContent(t, "undefined_item_ref.scp", itemContent)
		assertHasMessage(t, itemErrs, "UNDECLARED: 'I_MISSING_ITEM' not defined as ITEMDEF")

		spawnContent := joinLines(
			"[DEFNAME spawns_test]",
			"random_spawn { spawn_missing_group 1 }",
			"[EOF]",
		)

		spawnErrs := lintFromContent(t, "undefined_spawn_ref.scp", spawnContent)
		assertHasMessage(t, spawnErrs, "UNDECLARED: 'SPAWN_MISSING_GROUP' not defined as SPAWN")
	})

	t.Run("ValidReferences", func(t *testing.T) {
		cases := []struct {
			name    string
			content string
		}{
			{
				name: "ReferenceMatchesAnyDefID",
				content: joinLines(
					"[SPAWN c_08301]",
					"[DEFNAME spawns_test]",
					"random_spawn { c_08301 1 }",
					"[EOF]",
				),
			},
			{
				name: "DefnameInsideMultidef",
				content: joinLines(
					"[MULTIDEF 01431]",
					"DEFNAME=m_foundation_12x16",
					"[DEFNAME menus_test]",
					"random_menu { m_foundation_12x16 1 }",
					"[EOF]",
				),
			},
			{
				name: "DynamicFunctionReference",
				content: joinLines(
					"[FUNCTION f_test]",
					"SERV.LOG <DEF.F_MULTIS_<SRC.CTAG0.ACCOUNTLANG>_MULTI_CENTER>",
					"[EOF]",
				),
			},
			{
				name: "ItemDefnameAssignment",
				content: joinLines(
					"[ITEMDEF 03709]",
					"DEFNAME=i_fire_column",
					"[DEFNAME items_test]",
					"random_fx { i_fire_column 1 }",
					"[EOF]",
				),
			},
			{
				name: "ResdefnameAliasReference",
				content: joinLines(
					"[RESDEFNAME backward_compatibility_defs]",
					"i_dragon_egg_lamp_s i_lamp_dragon_s",
					"[DEFNAME items_test]",
					"random_lamps { i_dragon_egg_lamp_s 1 }",
					"[EOF]",
				),
			},
			{
				name: "ResResdefnameAliasReference",
				content: joinLines(
					"[RES_RESDEFNAME backward_compatibility_defs]",
					"i_dragon_egg_lamp_s i_lamp_dragon_s",
					"[DEFNAME items_test]",
					"random_lamps { i_dragon_egg_lamp_s 1 }",
					"[EOF]",
				),
			},
			{
				name: "OtherPrefixRefs",
				content: joinLines(
					"[FUNCTION f_test]",
					"RETURN 1",
					"[REGIONTYPE r_test]",
					"NAME=test",
					"[DEFNAME items_test]",
					"random_refs { f_test 1 r_test 1 }",
					"[EOF]",
				),
			},
		}

		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				assertNoErrors(t, lintFromContent(t, strings.ToLower(tc.name)+".scp", tc.content), tc.name)
			})
		}
	})
}

func TestLintSyntaxErrors(t *testing.T) {
	t.Run("InvalidBrackets", func(t *testing.T) {
		cases := []struct {
			name string
			line string
		}{
			{name: "ParenMismatch", line: "IF (1"},
			{name: "UnexpectedClose", line: "IF 1)"},
			{name: "BraceBracketMismatch", line: "MORE={1]"},
		}

		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				content := joinLines(
					"[ITEMDEF i_test]",
					tc.line,
					"ENDIF",
					"[EOF]",
				)

				errs := lintFromContent(t, strings.ToLower(tc.name)+".scp", content)
				assertHasMessage(t, errs, "SYNTAX: brackets")
			})
		}
	})

	t.Run("AngleComparisons", func(t *testing.T) {
		content := joinLines(
			"[ITEMDEF i_test]",
			"IF (<MOREY> > <MOREX>)",
			"ENDIF",
			"[EOF]",
		)

		assertNoErrors(t, lintFromContent(t, "angle_bracket_comparison.scp", content), "angle bracket comparison")
	})

	t.Run("EvalAngleExpressions", func(t *testing.T) {
		lines := []string{
			"SRC.ACT.MOREY=<EVAL ((<SRC.KILLS> >= 3) || (<SRC.KARMA> < -1000) || (<SRC.FLAGS>&002000000))>",
			"LOCAL.TEST=<EVAL (<MORE>)>/8",
			"LOCAL.TEST2=<EVAL (<MORE>)</8",
			"VAR.TEST=<EVAL (<MOREY> > <MOREX>)>",
			"VAR.TEST=<EVAL (<MOREY> <= <MOREX>)>",
		}

		for i, line := range lines {
			content := joinLines(
				"[ITEMDEF i_test]",
				line,
				"[EOF]",
			)

			assertNoErrors(t, lintFromContent(t, fmt.Sprintf("eval_angle_expr_%d.scp", i), content), fmt.Sprintf("eval angle case %d", i))
		}
	})
}

func TestLintDuplicateDefinitions(t *testing.T) {
	t.Run("AcrossFiles", func(t *testing.T) {
		dir := withTempScriptsDir(t)
		defTypes := []string{
			"ITEMDEF",
			"CHARDEF",
			"EVENTS",
			"FUNCTION",
			"REGIONTYPE",
			"AREADEF",
			"DIALOG",
			"MENU",
			"ROOMDEF",
			"SKILL",
			"SKILLCLASS",
			"SKILLMENU",
			"SPAWN",
			"SPELL",
			"TYPEDEF",
		}

		for _, defType := range defTypes {
			defType := defType
			t.Run(defType, func(t *testing.T) {
				defIndex := map[string]definitionLocation{}
				defnameIndex := map[string]definitionLocation{}
				idIndex := map[string]definitionLocation{}
				var references []referenceUse
				contentA := buildDefContent(defType, "dup")
				contentB := buildDefContent(defType, "dup")

				pathA := writeTempFile(t, dir, "dup_"+strings.ToLower(defType)+"_a.scp", contentA)
				pathB := writeTempFile(t, dir, "dup_"+strings.ToLower(defType)+"_b.scp", contentB)

				assertNoErrors(t, lintScriptFile(pathA, defIndex, defnameIndex, idIndex, &references), "first "+defType+" def")
				assertHasMessage(t, lintScriptFile(pathB, defIndex, defnameIndex, idIndex, &references), "DUPLICATE: '"+defType+" DUP' already defined")
			})
		}
	})

	t.Run("DialogSections", func(t *testing.T) {
		content := joinLines(
			"[DIALOG dialog]",
			"[DIALOG dialog TEXT]",
			"[DIALOG dialog BUTTON]",
			"[DIALOG dialog TEXT]",
			"[EOF]",
		)

		errs := lintFromContent(t, "dialog_sections.scp", content)

		if len(errs) != 1 {
			t.Fatalf("expected 1 error, got %d", len(errs))
		}
		assertHasMessage(t, errs, "DUPLICATE: 'DIALOG DIALOG TEXT' already defined")
	})
}

func TestLintTemplateChecks(t *testing.T) {
	t.Run("ValidTemplateReferences", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"CONTAINER=i_backpack",
			"ITEM=random_food",
			"ITEM=i_gold",
			"[TEMPLATE random_food]",
			"ITEM=i_apple",
			"[ITEMDEF i_backpack]",
			"[ITEMDEF i_gold]",
			"[ITEMDEF i_apple]",
			"[EOF]",
		)

		assertNoErrors(t, lintFromContent(t, "template_valid.scp", content), "valid template refs")
	})

	t.Run("TemplateRangeSpacing", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM={ 1 3 }",
			"[EOF]",
		)

		assertNoErrors(t, lintFromContent(t, "template_range_spacing.scp", content), "spaces inside a range")
	})

	t.Run("TemplateRangeCount", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM={1 2 3}",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_range_count.scp", content)
		assertHasMessage(t, errs, "SYNTAX: template range selector")
	})

	t.Run("TemplateRSelector", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM=i_sword_long,R1A",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_r_selector.scp", content)
		assertHasMessage(t, errs, "SYNTAX: template R selector")
	})

	t.Run("TemplateEmptyItem", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM=",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_empty_item.scp", content)
		assertHasMessage(t, errs, "LOGIC: ITEM missing value")
	})

	t.Run("TemplateEmptyContainer", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"CONTAINER=",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_empty_container.scp", content)
		assertHasMessage(t, errs, "LOGIC: CONTAINER missing value")
	})

	t.Run("UndefinedTemplateItem", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM=random_missing",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_missing_item.scp", content)
		assertHasMessage(t, errs, "UNDECLARED: 'RANDOM_MISSING' not defined as ITEMDEF/TEMPLATE")
	})

	t.Run("UndefinedContainerItem", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"CONTAINER=i_missing",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_missing_container.scp", content)
		assertHasMessage(t, errs, "UNDECLARED: 'I_MISSING' not defined as ITEMDEF")
	})

	t.Run("TemplateBrackets", func(t *testing.T) {
		content := joinLines(
			"[TEMPLATE loot_pack]",
			"ITEM={ random_food 1 0 3",
			"[EOF]",
		)

		errs := lintFromContent(t, "template_bad_brackets.scp", content)
		assertHasMessage(t, errs, "SYNTAX: brackets")
	})
}

func TestLintCommentSection(t *testing.T) {
	content := joinLines(
		"[COMMENT sphere_newb]",
		"If the player choose an race which has no template set, the",
		"default human template will be used by default.",
		"  [NEWBIE Alchemy]",
		"  IF 1",
		"[ITEMDEF i_test]",
		"[EOF]",
	)

	assertNoErrors(t, lintFromContent(t, "comment_section.scp", content), "comment section")
}

func TestLintBOMHeader(t *testing.T) {
	// A UTF-8 BOM on the first line must not hide the opening [SECTION] header,
	// otherwise the definition is missed and the header is mis-read as content.
	content := "\ufeff" + joinLines(
		"[FUNCTION f_test]",
		"return 1",
		"[FUNCTION f_caller]",
		"f_test",
		"[EOF]",
	)

	assertNoErrors(t, lintFromContent(t, "bom_header.scp", content), "BOM header")
}

func TestLintDataMemberAccess(t *testing.T) {
	// tag/var/local/ctag members are arbitrary names, not references to defs.
	lines := []string{
		"tag0.spawn_array=1",
		"var0.f_validate_spawns=1",
		"local.amt=<ctag.spawn_amt>",
		"local.spawn_array=<dlocal.f_missing>",
	}

	for i, line := range lines {
		content := joinLines(
			"[CHARDEF c_test]",
			"ON=@Create",
			line,
			"[EOF]",
		)
		assertNoErrors(t, lintFromContent(t, fmt.Sprintf("data_member_%d.scp", i), content), fmt.Sprintf("data member case %d", i))
	}
}

func TestLintDataMemberStillCatchesRealCall(t *testing.T) {
	// A function call on an object (I.f_missing) is a real reference and must
	// still be reported when undefined.
	content := joinLines(
		"[CHARDEF c_test]",
		"ON=@Create",
		"I.f_missing",
		"[EOF]",
	)

	assertHasMessage(t, lintFromContent(t, "object_call.scp", content), "UNDECLARED: 'F_MISSING'")
}

func TestLintMultidefReference(t *testing.T) {
	content := joinLines(
		"[MULTIDEF m_test_house]",
		"[ITEMDEF i_deed_test]",
		"MORE=m_test_house",
		"[EOF]",
	)

	assertNoErrors(t, lintFromContent(t, "multidef_reference.scp", content), "multidef reference")
}

func TestLintFlowControl(t *testing.T) {
	valid := map[string][]string{
		"EqualsInArguments": {
			"DOSWITCH <eval (<argn1>==1)>",
			"RETURN 0",
			"ENDDO",
			"FOR n 0 <eval (<argn1> >= 3)>",
			"ENDFOR",
		},
		"AlternativeEndTokens": {
			"DORAND 1",
			"RETURN 0",
			"ENDRAND",
			"DOSWITCH 0",
			"RETURN 0",
			"ENDSWITCH",
		},
		"ForTimerF":         {"FORTIMERF f_test", "ENDFOR"},
		"EndClosesAnyBlock": {"FORCHARS 5", "WHILE 1", "IF 1", "END", "END", "END"},
	}
	for name, lines := range valid {
		t.Run(name, func(t *testing.T) {
			assertNoErrors(t, lintFunction(t, lines...), name)
		})
	}

	invalid := []struct {
		name    string
		lines   []string
		message string
	}{
		{"LowercaseEmptyIf", []string{"if", "endif"}, "LOGIC: empty 'IF' statement."},
		{"ElseIf", []string{"IF 1", "ELSE IF (2)", "ENDIF"}, "LOGIC: 'ELSE IF' ignores its condition"},
		{"MissingSpace", []string{"IF(1==1)", "ENDIF"}, "SYNTAX: missing space after 'IF'"},
		{"MismatchedEnd", []string{"IF 1", "ENDFOR"}, "BLOCK: mismatch. 'IF' closed by 'ENDFOR'"},
		{"Endo", []string{"DORAND 1", "RETURN 0", "ENDO"}, "TYPO: 'ENDO' found"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			errs := lintFunction(t, tc.lines...)
			if len(errs) != 1 {
				t.Fatalf("expected 1 error, got %v", errs)
			}
			assertHasMessage(t, errs, tc.message)
		})
	}
}

func TestLintReferencesInAllLines(t *testing.T) {
	lines := []string{
		"IF (<f_missing>)",
		"WHILE <f_missing>",
		"SRC.EVENTS +f_missing",
		"SRC.SYSMESSAGE Hello <f_missing>",
	}
	for _, line := range lines {
		assertHasMessage(t, lintFunction(t, line), "UNDECLARED: 'F_MISSING'")
	}

	content := joinLines("[SKILLMENU sm_test]", "Title", "ON=i_missing <name>", "[EOF]")
	assertHasMessage(t, lintFromContent(t, "skillmenu.scp", content), "UNDECLARED: 'I_MISSING'")
}

func TestLintIgnoredReferences(t *testing.T) {
	assertNoErrors(t, lintFunction(t,
		"TAG.a.f_missing=1",
		"FLOAT.s_missing=1.0",
		"IF (<DEF0.i_missing>)",
		"ENDIF",
		"SRC.SYSMESSAGE f_missing is plain text :)",
		"SRC.NEWITEM i_dynamic<ARGN1>",
	), "ignored references")
}

func TestLintDefnameSyntax(t *testing.T) {
	content := joinLines(
		"[DEFNAME aliases]",
		"i_alias=i_real",
		"f_Coordonn\u00e9es \"text\"",
		"[ITEMDEF 01]",
		"DEFNAME = i_real",
		"[ITEMDEF 02]",
		"defname i_other",
		"[ITEMDEF 03]",
		"RESOURCES=1 i_alias, 1 i_other",
		"[TYPEDEFS]",
		"t_custom 200",
		"[ITEMDEF 04]",
		"TYPE=t_custom",
		"[EOF]",
	)

	assertNoErrors(t, lintFromContent(t, "defname_syntax.scp", content), "defname syntax")
}

func TestLintTextContent(t *testing.T) {
	content := joinLines(
		"[DIALOG d_test]",
		"0,0",
		"[DIALOG d_test TEXT]",
		"Smile :)",
		"End",
		"[NAMES names_test]",
		"1",
		"Else",
		"[RESOURCES]",
		"items/i_weapons.scp",
		"[ITEMDEF i_test]",
		"NAME=smile :)",
		"ON=@DClick",
		"SRC.OPENURL(https://example.com/a) // comment",
		"[EOF]",
	)

	assertNoErrors(t, lintFromContent(t, "text_content.scp", content), "text content")
}

func TestLintSections(t *testing.T) {
	t.Run("Unknown", func(t *testing.T) {
		errs := lintFromContent(t, "unknown_section.scp", joinLines("[ITEMDFE i_test]", "[EOF]"))
		assertHasMessage(t, errs, "SYNTAX: unknown section 'ITEMDFE'")
	})

	t.Run("WithoutArgumentsEndsPrevious", func(t *testing.T) {
		content := joinLines("[TEMPLATE tm_test]", "[MOONGATES]", "ITEM=", "[EOF]")
		assertNoErrors(t, lintFromContent(t, "no_args.scp", content), "section without arguments")
	})

	t.Run("ContentAfterEOF", func(t *testing.T) {
		content := joinLines("[EOF]", "[FUNCTION f_a]", "[FUNCTION f_a]")
		errs := lintFromContent(t, "after_eof.scp", content)
		if len(errs) != 1 {
			t.Fatalf("expected 1 error, got %v", errs)
		}
		assertHasMessage(t, errs, "CRITICAL: text found after [EOF].")
	})

	t.Run("RegionTypePerLandTile", func(t *testing.T) {
		content := joinLines(
			"[TYPEDEFS]", "t_grass 1", "t_rock 2",
			"[REGIONTYPE r_test t_grass]", "[REGIONTYPE r_test t_rock]",
			"[EOF]",
		)
		assertNoErrors(t, lintFromContent(t, "regiontype.scp", content), "region type per land tile")
	})

	t.Run("EquivalentNumericIDs", func(t *testing.T) {
		for _, id := range []string{"044", "0044", "68"} {
			content := joinLines("[CHARDEF 044]", "[CHARDEF "+id+"]", "[EOF]")
			assertHasMessage(t, lintFromContent(t, "ids.scp", content), "DUPLICATE: 'CHARDEF "+id+"'")
		}
	})
}

func TestLintTemplateValues(t *testing.T) {
	content := joinLines(
		"[TEMPLATE tm_test]",
		"ITEM=<DEF.random_item>,{10 1 20 5}",
		"[EOF]",
	)
	assertNoErrors(t, lintFromContent(t, "template_values.scp", content), "dynamic item and weighted amount")

	content = joinLines("[TEMPLATE tm_test]", "SELL=random_missing", "ITEM=i_missing", "[EOF]")
	errs := lintFromContent(t, "template_refs.scp", content)
	if len(errs) != 2 {
		t.Fatalf("expected 2 errors, got %v", errs)
	}
	assertHasMessage(t, errs, "UNDECLARED: 'RANDOM_MISSING'")
	assertHasMessage(t, errs, "UNDECLARED: 'I_MISSING'")
}

func TestPrintErrorEscapesAnnotation(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	var out strings.Builder
	printError(&out, lintIssue{file: "a,b.scp", line: 3, msg: "100%"})

	want := "::error file=a%2Cb.scp,line=3::a,b.scp:3: 100%25\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func lintFunction(t *testing.T, lines ...string) []lintIssue {
	t.Helper()
	content := append([]string{"[FUNCTION f_test]"}, lines...)
	return lintFromContent(t, "function.scp", joinLines(append(content, "[EOF]")...))
}

func joinLines(lines ...string) string {
	return strings.Join(append(lines, ""), "\n")
}

func lintFromContent(t *testing.T, name, content string) []lintIssue {
	t.Helper()
	dir := withTempScriptsDir(t)
	defIndex := map[string]definitionLocation{}
	defnameIndex := map[string]definitionLocation{}
	idIndex := map[string]definitionLocation{}
	var references []referenceUse

	path := writeTempFile(t, dir, name, content)
	errs := lintScriptFile(path, defIndex, defnameIndex, idIndex, &references)
	errs = append(errs, findUndefinedReferences(references, defIndex, defnameIndex, idIndex)...)
	return errs
}

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	return path
}

func buildDefContent(defType, id string) string {
	return strings.Join([]string{
		"[" + defType + " " + id + "]",
		"[EOF]",
		"",
	}, "\n")
}

func withTempScriptsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prevScriptsDir := scriptsRoot
	scriptsRoot = dir
	t.Cleanup(func() { scriptsRoot = prevScriptsDir })
	return dir
}

func assertNoErrors(t *testing.T, errs []lintIssue, context string) {
	t.Helper()
	if len(errs) == 0 {
		return
	}
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		parts = append(parts, e.msg)
	}
	t.Fatalf("expected no errors for %s, got %d: %s", context, len(errs), strings.Join(parts, " | "))
}

func assertHasMessage(t *testing.T, errs []lintIssue, needle string) {
	t.Helper()
	for _, e := range errs {
		if strings.Contains(e.msg, needle) {
			return
		}
	}
	t.Fatalf("expected error containing %q", needle)
}
