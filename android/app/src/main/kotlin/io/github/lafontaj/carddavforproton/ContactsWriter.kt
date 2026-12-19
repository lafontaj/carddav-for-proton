package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.content.ContentProviderClient
import android.content.ContentProviderOperation
import android.net.Uri
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Email
import android.provider.ContactsContract.CommonDataKinds.Event
import android.provider.ContactsContract.CommonDataKinds.Nickname
import android.provider.ContactsContract.CommonDataKinds.Note
import android.provider.ContactsContract.CommonDataKinds.Organization
import android.provider.ContactsContract.CommonDataKinds.Phone
import android.provider.ContactsContract.CommonDataKinds.StructuredName
import android.provider.ContactsContract.CommonDataKinds.StructuredPostal
import android.provider.ContactsContract.CommonDataKinds.Website
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import io.github.lafontaj.mobile.Book
import org.json.JSONArray
import org.json.JSONObject

/**
 * Writes the contacts of one account into the phone's contacts. Each raw
 * contact keeps the Proton identifier in SOURCE_ID and the version tag in
 * SYNC1, so that a synchronisation only fetches what changed.
 */
class ContactsWriter(private val account: Account, private val provider: ContentProviderClient) {

    data class Counts(val total: Int, val added: Int, val changed: Int, val removed: Int)

    private class Local(val id: Long, val etag: String?, val dirty: Boolean, val deleted: Boolean)

    private fun asSyncAdapter(uri: Uri): Uri = uri.buildUpon()
        .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true")
        .appendQueryParameter(RawContacts.ACCOUNT_NAME, account.name)
        .appendQueryParameter(RawContacts.ACCOUNT_TYPE, account.type)
        .build()

    private val rawUri = asSyncAdapter(RawContacts.CONTENT_URI)
    private val dataUri = asSyncAdapter(Data.CONTENT_URI)

    fun sync(book: Book): Counts {
        val remote = LinkedHashMap<String, String>()
        val list = JSONArray(book.list())
        for (i in 0 until list.length()) {
            val e = list.getJSONObject(i)
            remote[e.getString("id")] = e.getString("etag")
        }

        val local = HashMap<String, Local>()
        val orphans = ArrayList<Long>()
        provider.query(
            rawUri,
            arrayOf(RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1, RawContacts.DIRTY, RawContacts.DELETED),
            "${RawContacts.ACCOUNT_NAME}=? AND ${RawContacts.ACCOUNT_TYPE}=?",
            arrayOf(account.name, account.type), null
        )?.use { c ->
            while (c.moveToNext()) {
                val source = c.getString(1)
                val row = Local(c.getLong(0), c.getString(2), c.getInt(3) != 0, c.getInt(4) != 0)
                if (source == null) orphans.add(row.id) else local[source] = row
            }
        }

        val ops = ArrayList<ContentProviderOperation>()
        var added = 0
        var changed = 0
        var removed = 0

        // Gone at Proton, or added on the phone: removed from the phone.
        for (id in orphans) {
            ops.add(ContentProviderOperation.newDelete(itemUri(rawUri, id)).build())
        }
        for ((source, row) in local) {
            if (source !in remote) {
                ops.add(ContentProviderOperation.newDelete(itemUri(rawUri, row.id)).build())
                removed++
            }
        }
        flush(ops)

        for ((id, etag) in remote) {
            val row = local[id]
            // A contact changed or deleted on the phone is put back as Proton has it.
            if (row != null && row.etag == etag && !row.dirty && !row.deleted) continue
            val contact = JSONObject(book.get(id))
            if (row == null || row.deleted) {
                if (row != null) ops.add(ContentProviderOperation.newDelete(itemUri(rawUri, row.id)).build())
                val back = ops.size
                ops.add(
                    ContentProviderOperation.newInsert(rawUri)
                        .withValue(RawContacts.ACCOUNT_NAME, account.name)
                        .withValue(RawContacts.ACCOUNT_TYPE, account.type)
                        .withValue(RawContacts.SOURCE_ID, id)
                        .withValue(RawContacts.SYNC1, contact.optString("etag", etag))
                        .build()
                )
                addData(ops, contact) { it.withValueBackReference(Data.RAW_CONTACT_ID, back) }
                if (row == null) added++ else changed++
            } else {
                ops.add(
                    ContentProviderOperation.newUpdate(itemUri(rawUri, row.id))
                        .withValue(RawContacts.SYNC1, contact.optString("etag", etag))
                        .withValue(RawContacts.DIRTY, 0)
                        .build()
                )
                ops.add(
                    ContentProviderOperation.newDelete(dataUri)
                        .withSelection("${Data.RAW_CONTACT_ID}=?", arrayOf(row.id.toString()))
                        .build()
                )
                addData(ops, contact) { it.withValue(Data.RAW_CONTACT_ID, row.id) }
                changed++
            }
            if (ops.size > 300) flush(ops)
        }
        flush(ops)

        return Counts(remote.size, added, changed, removed)
    }

    private fun flush(ops: ArrayList<ContentProviderOperation>) {
        if (ops.isEmpty()) return
        provider.applyBatch(ops)
        ops.clear()
    }

    private fun itemUri(uri: Uri, id: Long): Uri =
        uri.buildUpon().appendPath(id.toString()).build()

    /** Adds the data rows of a contact; raw links each row to its raw contact. */
    private fun addData(
        ops: ArrayList<ContentProviderOperation>, c: JSONObject,
        raw: (ContentProviderOperation.Builder) -> ContentProviderOperation.Builder
    ) {
        fun row(mime: String, vararg values: Pair<String, Any?>) {
            // A row with no text at all says nothing: left out.
            if (values.none { (it.second as? String)?.isNotEmpty() == true }) return
            var b = raw(ContentProviderOperation.newInsert(dataUri)).withValue(Data.MIMETYPE, mime)
            for ((k, v) in values) if (v != null && v != "") b = b.withValue(k, v)
            ops.add(b.build())
        }

        c.optJSONObject("name")?.let { n ->
            row(
                StructuredName.CONTENT_ITEM_TYPE,
                StructuredName.DISPLAY_NAME to n.optString("formatted"),
                StructuredName.GIVEN_NAME to n.optString("given"),
                StructuredName.FAMILY_NAME to n.optString("family"),
                StructuredName.MIDDLE_NAME to n.optString("middle"),
                StructuredName.PREFIX to n.optString("prefix"),
                StructuredName.SUFFIX to n.optString("suffix"),
            )
        }
        c.optJSONArray("nicknames")?.forEachString { row(Nickname.CONTENT_ITEM_TYPE, Nickname.NAME to it) }
        c.optJSONArray("phones")?.forEachObject { p ->
            val (type, label) = phoneType(p.optString("kind"), p.optString("label"))
            row(Phone.CONTENT_ITEM_TYPE, Phone.NUMBER to p.optString("value"), Phone.TYPE to type, Phone.LABEL to label)
        }
        c.optJSONArray("emails")?.forEachObject { e ->
            val (type, label) = placeType(e.optString("kind"), e.optString("label"), Email.TYPE_HOME, Email.TYPE_WORK, Email.TYPE_OTHER, Email.TYPE_CUSTOM)
            row(Email.CONTENT_ITEM_TYPE, Email.ADDRESS to e.optString("value"), Email.TYPE to type, Email.LABEL to label)
        }
        c.optJSONArray("addresses")?.forEachObject { a ->
            val (type, label) = placeType(
                a.optString("kind"), a.optString("label"),
                StructuredPostal.TYPE_HOME, StructuredPostal.TYPE_WORK, StructuredPostal.TYPE_OTHER, StructuredPostal.TYPE_CUSTOM
            )
            row(
                StructuredPostal.CONTENT_ITEM_TYPE,
                StructuredPostal.STREET to a.optString("street"),
                StructuredPostal.POBOX to a.optString("pobox"),
                StructuredPostal.CITY to a.optString("locality"),
                StructuredPostal.REGION to a.optString("region"),
                StructuredPostal.POSTCODE to a.optString("postcode"),
                StructuredPostal.COUNTRY to a.optString("country"),
                StructuredPostal.TYPE to type, StructuredPostal.LABEL to label,
            )
        }
        c.optJSONObject("org")?.let { o ->
            if (o.optString("company").isNotEmpty() || o.optString("department").isNotEmpty() || o.optString("title").isNotEmpty()) {
                row(
                    Organization.CONTENT_ITEM_TYPE,
                    Organization.COMPANY to o.optString("company"),
                    Organization.DEPARTMENT to o.optString("department"),
                    Organization.TITLE to o.optString("title"),
                    Organization.TYPE to Organization.TYPE_WORK,
                )
            }
        }
        c.optString("note").takeIf { it.isNotEmpty() }?.let { row(Note.CONTENT_ITEM_TYPE, Note.NOTE to it) }
        c.optString("birthday").takeIf { it.isNotEmpty() }?.let {
            row(Event.CONTENT_ITEM_TYPE, Event.START_DATE to it, Event.TYPE to Event.TYPE_BIRTHDAY)
        }
        c.optJSONArray("urls")?.forEachString { row(Website.CONTENT_ITEM_TYPE, Website.URL to it, Website.TYPE to Website.TYPE_OTHER) }
    }

    private fun phoneType(kind: String, label: String): Pair<Int, String?> = when (kind) {
        "mobile" -> Phone.TYPE_MOBILE to null
        "home" -> Phone.TYPE_HOME to null
        "work" -> Phone.TYPE_WORK to null
        "fax_home" -> Phone.TYPE_FAX_HOME to null
        "fax_work" -> Phone.TYPE_FAX_WORK to null
        "pager" -> Phone.TYPE_PAGER to null
        "main" -> Phone.TYPE_MAIN to null
        "custom" -> Phone.TYPE_CUSTOM to label
        else -> Phone.TYPE_OTHER to null
    }

    private fun placeType(kind: String, label: String, home: Int, work: Int, other: Int, custom: Int): Pair<Int, String?> =
        when (kind) {
            "home" -> home to null
            "work" -> work to null
            "custom" -> custom to label
            else -> other to null
        }

    private inline fun JSONArray.forEachObject(action: (JSONObject) -> Unit) {
        for (i in 0 until length()) optJSONObject(i)?.let(action)
    }

    private inline fun JSONArray.forEachString(action: (String) -> Unit) {
        for (i in 0 until length()) optString(i).takeIf { it.isNotEmpty() }?.let(action)
    }
}
