package dev.kit.console

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LogicTest {
    @Test
    fun vaultSecretNameKeepsUppercaseLettersDigitsAndUnderscores() {
        assertEquals("API_TOKEN", vaultSecretName("api_token"))
        assertEquals("APITOKEN", vaultSecretName("api token!"))
        assertEquals("", vaultSecretName("   "))
    }

    @Test
    fun matchesTreatsABlankQueryAsEverything() {
        assertTrue(matches("  "))
        assertTrue(matches("Kit", "hatch", "Kit console"))
        assertFalse(matches("missing", "hatch", "bridge"))
    }

    @Test
    fun prettyKeyTurnsDotsAndUnderscoresIntoWords() {
        assertEquals("Logging · Retention days", prettyKey("logging.retention_days"))
    }

    @Test
    fun fmtNumDropsATrailingZero() {
        assertEquals("2", fmtNum(2.0))
        assertEquals("2.5", fmtNum(2.5))
    }

    @Test
    fun rangeTextDescribesTheSchemaBounds() {
        val both = SchemaEntry("int", emptyList(), emptyMap(), 1.0, 9.0, "", false)
        val floor = SchemaEntry("int", emptyList(), emptyMap(), 1.0, null, "", false)
        val open = SchemaEntry("int", emptyList(), emptyMap(), null, null, "", false)
        assertEquals(", 1 to 9", rangeText(both))
        assertEquals(", at least 1", rangeText(floor))
        assertEquals("", rangeText(open))
    }

    @Test
    fun fmtMemAndFmtAgeUseTheNextUnitAtTheBoundary() {
        assertEquals("512 MB", fmtMem(512L * 1048576))
        assertEquals("1.0 GB", fmtMem(1024L * 1048576))
        assertEquals("59s", fmtAge(59))
        assertEquals("1m", fmtAge(60))
        assertEquals("1h", fmtAge(3600))
        assertEquals("1d", fmtAge(86400))
    }

    @Test
    fun splitFrontMatterReadsQuotedFieldsAndLeavesTheBody() {
        val parsed = splitFrontMatter("---\ntitle: \"Hello\"\n---\n\nBody\n")
        assertEquals("Hello", parsed.fields["title"])
        assertEquals("Body\n", parsed.body)
        val plain = splitFrontMatter("no front matter")
        assertTrue(plain.fields.isEmpty())
        assertEquals("no front matter", plain.body)
    }

    @Test
    fun twelveGbSkuSaysFold7EvenWhenVisibleRamIsLower() {
        assertEquals("This phone is a 12 GB Fold 7.", phoneRamLine(12.0, "10.8"))
        assertEquals("10.8 GB", phoneRamLine(0.0, "10.8"))
        assertEquals("", phoneRamLine(0.0, null))
    }

    @Test
    fun resolveDocLinkStaysInsideTheHub() {
        assertEquals("runbooks/skills.md", resolveDocLink("runbooks/kit.md", "skills.md"))
        assertEquals("docs/a.md", resolveDocLink("runbooks/kit.md", "../docs/a.md"))
        assertNull(resolveDocLink("runbooks/kit.md", "https://example.com"))
        assertNull(resolveDocLink("runbooks/kit.md", "#local"))
    }
}
