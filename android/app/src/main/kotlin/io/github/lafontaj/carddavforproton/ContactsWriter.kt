package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.content.ContentProviderClient
import android.content.ContentProviderOperation
import android.content.ContentValues
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.ContactsContract
import android.util.Base64
import android.provider.ContactsContract.CommonDataKinds.Email
import android.provider.ContactsContract.CommonDataKinds.Event
import android.provider.ContactsContract.CommonDataKinds.Nickname
import android.provider.ContactsContract.CommonDataKinds.Note
import android.provider.ContactsContract.CommonDataKinds.Organization
import android.provider.ContactsContract.CommonDataKinds.Phone
import android.provider.ContactsContract.CommonDataKinds.Photo
import android.provider.ContactsContract.CommonDataKinds.StructuredName
import android.provider.ContactsContract.CommonDataKinds.StructuredPostal
import android.provider.ContactsContract.CommonDataKinds.Website
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import io.github.lafontaj.mobile.Book
import io.github.lafontaj.mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.security.MessageDigest

/**
 * Synchronises the contacts of one account. Each raw contact keeps the
 * Proton identifier in SOURCE_ID and the version tag in SYNC1. For its
 * photo it keeps the tag of the image Proton holds in SYNC2, and in SYNC3
 * the tag of the image as the phone stored it: Android compresses every
 * photo it is given again, so the photo read back never matches the one
 * written, and SYNC3 is how a photo changed on the phone is told from one
 * merely read back. SYNC4 names the form of what was written, so that a
 * contact written by an older version is brought in again once.
 *
 * A pass first sends the changes made on the phone (created, changed,
 * deleted), then brings in those made at Proton, fetching only the
 * contacts whose version changed.
 */
class ContactsWriter(private val account: Account, private val provider: ContentProviderClient) {

    data class Counts(
        val total: Int, val added: Int, val changed: Int, val removed: Int,
        val sent: Int, val conflicts: Int, val held: Int,
        /** The names of the contacts in conflict, for the notification. */
        val conflictNames: List<String> = emptyList(),
        /** Contacts Proton refused, each as its name and Proton's reason. */
        val refused: List<String> = emptyList(),
    )

    /** What the user decided about deletions, and the limit above which they are held. */
    class Deletions(val limit: Int, val confirmed: Boolean, val restore: Boolean)

    private class Sent(
        val sent: Int, val conflicts: Int, val held: Int, val keepDeleted: Set<String>, val conflictNames: List<String>,
        val refused: List<String>, val keepRefused: Set<String>,
    )

    private class Local(val id: Long, val etag: String?, val dirty: Boolean, val deleted: Boolean, val format: String?)

    /** What the phone did to a contact's photo, to send along with it. */
    private class PhotoSent(val change: String, val tag: String?, val stored: String?)

    private fun asSyncAdapter(uri: Uri): Uri = uri.buildUpon()
        .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true")
        .appendQueryParameter(RawContacts.ACCOUNT_NAME, account.name)
        .appendQueryParameter(RawContacts.ACCOUNT_TYPE, account.type)
        .build()

    private val rawUri = asSyncAdapter(RawContacts.CONTENT_URI)
    private val dataUri = asSyncAdapter(Data.CONTENT_URI)

    fun sync(book: Book, deletions: Deletions): Counts {
        val up = send(book, deletions)
        val down = receive(book, up.keepDeleted + up.keepRefused)
        return down.copy(
            sent = up.sent, conflicts = up.conflicts, held = up.held,
            conflictNames = up.conflictNames, refused = up.refused,
        )
    }

    /** Sends the changes made on the phone to Proton. */
    private fun send(book: Book, deletions: Deletions): Sent {
        var sent = 0
        var conflicts = 0
        val conflictNames = ArrayList<String>()
        val created = ArrayList<Long>()
        val changed = ArrayList<Pair<Long, Local>>()
        val deleted = ArrayList<Pair<String, Long>>()
        val sources = HashMap<Long, String>()
        // A contact Proton refuses stays as it is on the phone, waiting to
        // be corrected, and is sent again at each pass; the others go on.
        val refused = ArrayList<String>()
        val keepRefused = HashSet<String>()

        provider.query(
            rawUri,
            arrayOf(RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1, RawContacts.DIRTY, RawContacts.DELETED, RawContacts.SYNC4),
            "${RawContacts.ACCOUNT_NAME}=? AND ${RawContacts.ACCOUNT_TYPE}=? AND " +
                "(${RawContacts.DIRTY}=1 OR ${RawContacts.DELETED}=1)",
            arrayOf(account.name, account.type), null
        )?.use { c ->
            while (c.moveToNext()) {
                val id = c.getLong(0)
                val source = c.getString(1)
                val row = Local(id, c.getString(2), c.getInt(3) != 0, c.getInt(4) != 0, c.getString(5))
                when {
                    row.deleted && source == null -> provider.delete(itemUri(rawUri, id), null, null)
                    row.deleted -> deleted.add(source!! to id)
                    source == null -> created.add(id)
                    else -> {
                        sources[id] = source
                        changed.add(id to row)
                    }
                }
            }
        }

        for (id in created) {
            val contact = read(id)
            // A contact being typed may have no field yet: next pass.
            if (contact.length() == 0) continue
            val photo = photoToSend(id, contact)
            val entry = try {
                JSONObject(book.create(contact.toString()))
            } catch (e: Exception) {
                if (book.lastFailure() != Mobile.FailRefused) throw e
                refused.add(refusal(contact, e))
                continue
            }
            provider.update(
                itemUri(rawUri, id),
                ContentValues().apply {
                    put(RawContacts.SOURCE_ID, entry.getString("id"))
                    put(RawContacts.SYNC1, entry.getString("etag"))
                    put(RawContacts.SYNC4, FORMAT)
                    put(RawContacts.DIRTY, 0)
                    putPhotoTags(photo)
                }, null, null
            )
            sent++
        }

        for ((id, row) in changed) {
            val contact = read(id)
            val photo = photoToSend(id, contact)
            try {
                val entry = JSONObject(book.update(sources.getValue(id), row.etag ?: "", contact.toString()))
                provider.update(
                    itemUri(rawUri, id),
                    ContentValues().apply {
                        put(RawContacts.SYNC1, entry.getString("etag"))
                        put(RawContacts.DIRTY, 0)
                        putPhotoTags(photo)
                    }, null, null
                )
                sent++
            } catch (e: Exception) {
                when (book.lastFailure()) {
                    // Changed at Proton too: Proton's version wins and is
                    // brought in below; the phone's version is in the trash.
                    Mobile.FailConflict -> {
                        conflicts++
                        contact.optJSONObject("name")?.optString("formatted")?.takeIf { it.isNotBlank() }?.let { conflictNames.add(it) }
                    }
                    // Kept as the phone has it, not overwritten below.
                    Mobile.FailRefused -> {
                        refused.add(refusal(contact, e))
                        keepRefused.add(sources.getValue(id))
                    }
                    else -> throw e
                }
            }
        }

        val keep = HashSet<String>()
        when {
            deletions.restore -> {
                // Brought back below, as Proton has them.
            }
            deleted.size > deletions.limit && !deletions.confirmed -> {
                deleted.forEach { keep.add(it.first) }
                return Sent(sent, conflicts, deleted.size, keep, conflictNames, refused, keepRefused)
            }
            else -> for ((source, id) in deleted) {
                book.delete(source)
                provider.delete(itemUri(rawUri, id), null, null)
                sent++
            }
        }
        return Sent(sent, conflicts, 0, keep, conflictNames, refused, keepRefused)
    }

    /** A refused contact, as its name and the reason Proton gave. */
    private fun refusal(contact: JSONObject, e: Exception): String {
        val n = contact.optJSONObject("name")
        val name = n?.optString("formatted")?.takeIf { it.isNotBlank() }
            ?: listOfNotNull(n?.optString("given"), n?.optString("family")).filter { it.isNotBlank() }.joinToString(" ")
                .ifBlank { contact.optJSONArray("emails")?.optJSONObject(0)?.optString("value") ?: "?" }
        val reason = (e.message ?: "").removePrefix("refused:").trim()
        return if (reason.isEmpty()) name else "$name ($reason)"
    }

    /** Brings in the changes made at Proton. keepDeleted are deletions held back. */
    private fun receive(book: Book, keepDeleted: Set<String>): Counts {
        val remote = LinkedHashMap<String, String>()
        val list = JSONArray(book.list())
        for (i in 0 until list.length()) {
            val e = list.getJSONObject(i)
            remote[e.getString("id")] = e.getString("etag")
        }

        val local = HashMap<String, Local>()
        provider.query(
            rawUri,
            arrayOf(RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1, RawContacts.DIRTY, RawContacts.DELETED, RawContacts.SYNC4),
            "${RawContacts.ACCOUNT_NAME}=? AND ${RawContacts.ACCOUNT_TYPE}=?",
            arrayOf(account.name, account.type), null
        )?.use { c ->
            while (c.moveToNext()) {
                val source = c.getString(1)
                val row = Local(c.getLong(0), c.getString(2), c.getInt(3) != 0, c.getInt(4) != 0, c.getString(5))
                if (source != null) local[source] = row
            }
        }

        val ops = ArrayList<ContentProviderOperation>()
        var added = 0
        var changed = 0
        var removed = 0
        var pending = 0
        val withPhoto = ArrayList<String>()

        // Gone at Proton: removed from the phone.
        for ((source, row) in local) {
            if (source !in remote) {
                ops.add(ContentProviderOperation.newDelete(itemUri(rawUri, row.id)).build())
                removed++
            }
        }
        flush(ops)

        for ((id, etag) in remote) {
            val row = local[id]
            if (id in keepDeleted) continue
            // A contact the phone could not send is put back as Proton has it.
            if (row != null && row.etag == etag && !row.dirty && !row.deleted && row.format == FORMAT) continue
            val contact = JSONObject(book.get(id))
            // A batch crosses to the contacts provider in one transaction,
            // through a buffer of about 1 MB that every caller shares:
            // flushed before this contact would make it heavy, so that a
            // contact's rows are never split and a batch stays small.
            val weight = contact.optString("photo").length * 3 / 4
            if (ops.isNotEmpty() && (ops.size >= BATCH_OPS || pending + weight > BATCH_BYTES)) {
                flush(ops)
                pending = 0
            }
            val photoTag = contact.optString("photoTag").ifEmpty { null }
            if (photoTag != null) withPhoto.add(id)
            if (row == null || row.deleted) {
                if (row != null) ops.add(ContentProviderOperation.newDelete(itemUri(rawUri, row.id)).build())
                val back = ops.size
                ops.add(
                    ContentProviderOperation.newInsert(rawUri)
                        .withValue(RawContacts.ACCOUNT_NAME, account.name)
                        .withValue(RawContacts.ACCOUNT_TYPE, account.type)
                        .withValue(RawContacts.SOURCE_ID, id)
                        .withValue(RawContacts.SYNC1, contact.optString("etag", etag))
                        .withValue(RawContacts.SYNC2, photoTag)
                        .withValue(RawContacts.SYNC3, null)
                        .withValue(RawContacts.SYNC4, FORMAT)
                        .build()
                )
                pending += addData(ops, contact) { it.withValueBackReference(Data.RAW_CONTACT_ID, back) }
                if (row == null) added++ else changed++
            } else {
                ops.add(
                    ContentProviderOperation.newUpdate(itemUri(rawUri, row.id))
                        .withValue(RawContacts.SYNC1, contact.optString("etag", etag))
                        .withValue(RawContacts.SYNC2, photoTag)
                        .withValue(RawContacts.SYNC3, null)
                        .withValue(RawContacts.SYNC4, FORMAT)
                        .withValue(RawContacts.DIRTY, 0)
                        .build()
                )
                ops.add(
                    ContentProviderOperation.newDelete(dataUri)
                        .withSelection("${Data.RAW_CONTACT_ID}=?", arrayOf(row.id.toString()))
                        .build()
                )
                pending += addData(ops, contact) { it.withValue(Data.RAW_CONTACT_ID, row.id) }
                changed++
            }
        }
        flush(ops)
        notePhotosAsStored(withPhoto)

        return Counts(remote.size, added, changed, removed, 0, 0, 0)
    }

    private fun flush(ops: ArrayList<ContentProviderOperation>) {
        if (ops.isEmpty()) return
        provider.applyBatch(ops)
        ops.clear()
    }

    private fun itemUri(uri: Uri, id: Long): Uri =
        uri.buildUpon().appendPath(id.toString()).build()

    /**
     * Adds the data rows of a contact; raw links each row to its raw
     * contact. Returns the size of its photo, which weighs on the batch.
     */
    private fun addData(
        ops: ArrayList<ContentProviderOperation>, c: JSONObject,
        raw: (ContentProviderOperation.Builder) -> ContentProviderOperation.Builder
    ): Int {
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

        val image = c.optString("photo").takeIf { it.isNotEmpty() }
            ?.let { runCatching { Base64.decode(it, Base64.DEFAULT) }.getOrNull() }
            ?: return 0
        ops.add(
            raw(ContentProviderOperation.newInsert(dataUri))
                .withValue(Data.MIMETYPE, Photo.CONTENT_ITEM_TYPE)
                .withValue(Photo.PHOTO, image)
                .build()
        )
        return image.size
    }

    /**
     * Notes, for each contact brought in with a photo, the tag of the image
     * as the phone stored it, so that reading it back later is not taken
     * for a change.
     */
    private fun notePhotosAsStored(sources: List<String>) {
        for (source in sources) {
            provider.query(
                rawUri, arrayOf(RawContacts._ID), "${RawContacts.SOURCE_ID}=?", arrayOf(source), null
            )?.use { c ->
                while (c.moveToNext()) {
                    val id = c.getLong(0)
                    val stored = storedPhoto(id) ?: continue
                    provider.update(
                        itemUri(rawUri, id),
                        ContentValues().apply { put(RawContacts.SYNC3, tagOf(stored)) }, null, null
                    )
                }
            }
        }
    }

    /**
     * Decides what to send of a contact's photo and adds it to contact.
     * A photo is sent only when it changed on the phone, made as small as
     * the photos Proton's web client keeps; one removed on the phone is
     * removed at Proton. Returns what to note once Proton has it.
     */
    private fun photoToSend(rawId: Long, contact: JSONObject): PhotoSent? {
        var protonTag: String? = null
        var storedTag: String? = null
        provider.query(
            itemUri(rawUri, rawId), arrayOf(RawContacts.SYNC2, RawContacts.SYNC3), null, null, null
        )?.use { c ->
            if (c.moveToFirst()) {
                protonTag = c.getString(0)
                storedTag = c.getString(1)
            }
        }
        val stored = storedPhoto(rawId)
        if (stored == null) {
            if (protonTag == null) return null
            contact.put("photoChange", "remove")
            return PhotoSent("remove", null, null)
        }
        val now = tagOf(stored)
        if (now == storedTag) return null
        val image = smaller(stored) ?: return null
        contact.put("photoChange", "set")
        contact.put("photo", Base64.encodeToString(image, Base64.NO_WRAP))
        return PhotoSent("set", tagOf(image), now)
    }

    private fun ContentValues.putPhotoTags(photo: PhotoSent?) {
        photo ?: return
        put(RawContacts.SYNC2, photo.tag)
        put(RawContacts.SYNC3, photo.stored)
    }

    /**
     * The photo of a raw contact as the phone stores it: the large image
     * when there is one, otherwise the thumbnail. Null without a photo.
     */
    private fun storedPhoto(rawId: Long): ByteArray? {
        var thumbnail: ByteArray? = null
        var fileId: Long? = null
        provider.query(
            dataUri, arrayOf(Photo.PHOTO, Photo.PHOTO_FILE_ID),
            "${Data.RAW_CONTACT_ID}=? AND ${Data.MIMETYPE}=?",
            arrayOf(rawId.toString(), Photo.CONTENT_ITEM_TYPE), null
        )?.use { c ->
            if (c.moveToFirst()) {
                thumbnail = if (c.isNull(0)) null else c.getBlob(0)
                fileId = if (c.isNull(1)) null else c.getLong(1)
            }
        }
        val large = fileId?.let { id ->
            runCatching {
                provider.openAssetFile(
                    itemUri(ContactsContract.DisplayPhoto.CONTENT_URI, id), "r"
                )?.use { it.createInputStream().readBytes() }
            }.getOrNull()
        }
        return large ?: thumbnail
    }

    /** An image made as small as the photos Proton's web client keeps. */
    private fun smaller(image: ByteArray): ByteArray? {
        val bmp = BitmapFactory.decodeByteArray(image, 0, image.size) ?: return null
        val short = minOf(bmp.width, bmp.height)
        val scaled = if (short > PHOTO_SIDE) {
            Bitmap.createScaledBitmap(
                bmp, bmp.width * PHOTO_SIDE / short, bmp.height * PHOTO_SIDE / short, true
            )
        } else bmp
        val out = ByteArrayOutputStream()
        scaled.compress(Bitmap.CompressFormat.JPEG, PHOTO_QUALITY, out)
        return out.toByteArray()
    }

    /** The tag of an image: the same as the Go part gives it. */
    private fun tagOf(image: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(image).take(8).joinToString("") { "%02x".format(it) }

    /** Reads a raw contact back into the fields the Go part expects. */
    private fun read(rawId: Long): JSONObject {
        val out = JSONObject()
        val phones = JSONArray()
        val emails = JSONArray()
        val addresses = JSONArray()
        val nicknames = JSONArray()
        val urls = JSONArray()
        val notes = ArrayList<String>()
        provider.query(
            dataUri, null, "${Data.RAW_CONTACT_ID}=?", arrayOf(rawId.toString()), null
        )?.use { c ->
            fun col(name: String): String = c.getColumnIndex(name).let { if (it < 0) "" else c.getString(it) ?: "" }
            fun int(name: String): Int = c.getColumnIndex(name).let { if (it < 0 || c.isNull(it)) 0 else c.getInt(it) }
            while (c.moveToNext()) {
                when (col(Data.MIMETYPE)) {
                    StructuredName.CONTENT_ITEM_TYPE -> out.put("name", JSONObject().apply {
                        putText("formatted", col(StructuredName.DISPLAY_NAME))
                        putText("given", col(StructuredName.GIVEN_NAME))
                        putText("family", col(StructuredName.FAMILY_NAME))
                        putText("middle", col(StructuredName.MIDDLE_NAME))
                        putText("prefix", col(StructuredName.PREFIX))
                        putText("suffix", col(StructuredName.SUFFIX))
                    })
                    Nickname.CONTENT_ITEM_TYPE -> col(Nickname.NAME).takeIf { it.isNotBlank() }?.let { nicknames.put(it.trim()) }
                    Phone.CONTENT_ITEM_TYPE -> col(Phone.NUMBER).takeIf { it.isNotBlank() }?.let { v ->
                        val (kind, label) = phoneKind(int(Phone.TYPE), col(Phone.LABEL))
                        phones.put(typed(v, kind, label))
                    }
                    Email.CONTENT_ITEM_TYPE -> col(Email.ADDRESS).takeIf { it.isNotBlank() }?.let { v ->
                        val (kind, label) = placeKind(int(Email.TYPE), col(Email.LABEL), Email.TYPE_HOME, Email.TYPE_WORK, Email.TYPE_CUSTOM)
                        emails.put(typed(v, kind, label))
                    }
                    StructuredPostal.CONTENT_ITEM_TYPE -> {
                        val a = JSONObject()
                        a.putText("street", col(StructuredPostal.STREET))
                        a.putText("pobox", col(StructuredPostal.POBOX))
                        a.putText("locality", col(StructuredPostal.CITY))
                        a.putText("region", col(StructuredPostal.REGION))
                        a.putText("postcode", col(StructuredPostal.POSTCODE))
                        a.putText("country", col(StructuredPostal.COUNTRY))
                        // An address typed as one block has no parts.
                        if (a.length() == 0) a.putText("street", col(StructuredPostal.FORMATTED_ADDRESS))
                        if (a.length() > 0) {
                            val (kind, label) = placeKind(
                                int(StructuredPostal.TYPE), col(StructuredPostal.LABEL),
                                StructuredPostal.TYPE_HOME, StructuredPostal.TYPE_WORK, StructuredPostal.TYPE_CUSTOM
                            )
                            a.put("kind", kind)
                            if (label != null) a.put("label", label)
                            addresses.put(a)
                        }
                    }
                    Organization.CONTENT_ITEM_TYPE -> out.put("org", JSONObject().apply {
                        putText("company", col(Organization.COMPANY))
                        putText("department", col(Organization.DEPARTMENT))
                        putText("title", col(Organization.TITLE))
                    })
                    Note.CONTENT_ITEM_TYPE -> col(Note.NOTE).takeIf { it.isNotBlank() }?.let { notes.add(it.trim()) }
                    Event.CONTENT_ITEM_TYPE -> if (int(Event.TYPE) == Event.TYPE_BIRTHDAY) {
                        out.putText("birthday", col(Event.START_DATE))
                    }
                    Website.CONTENT_ITEM_TYPE -> col(Website.URL).takeIf { it.isNotBlank() }?.let { urls.put(it.trim()) }
                }
            }
        }
        if (nicknames.length() > 0) out.put("nicknames", nicknames)
        if (phones.length() > 0) out.put("phones", phones)
        if (emails.length() > 0) out.put("emails", emails)
        if (addresses.length() > 0) out.put("addresses", addresses)
        if (urls.length() > 0) out.put("urls", urls)
        if (notes.isNotEmpty()) out.put("note", notes.joinToString("\n\n"))
        return out
    }

    private fun JSONObject.putText(key: String, value: String) {
        if (value.isNotBlank()) put(key, value.trim())
    }

    private fun typed(value: String, kind: String, label: String?) = JSONObject().apply {
        put("value", value.trim())
        put("kind", kind)
        if (label != null) put("label", label)
    }

    private fun phoneKind(type: Int, label: String): Pair<String, String?> = when (type) {
        Phone.TYPE_MOBILE -> "mobile" to null
        Phone.TYPE_HOME -> "home" to null
        Phone.TYPE_WORK -> "work" to null
        Phone.TYPE_FAX_HOME -> "fax_home" to null
        Phone.TYPE_FAX_WORK -> "fax_work" to null
        Phone.TYPE_PAGER -> "pager" to null
        Phone.TYPE_MAIN -> "main" to null
        Phone.TYPE_CUSTOM -> if (label.isNotBlank()) "custom" to label.trim() else "other" to null
        else -> "other" to null
    }

    private fun placeKind(type: Int, label: String, home: Int, work: Int, custom: Int): Pair<String, String?> = when (type) {
        home -> "home" to null
        work -> "work" to null
        custom -> if (label.isNotBlank()) "custom" to label.trim() else "other" to null
        else -> "other" to null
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

    private companion object {
        /** The form of what is written; see the class description. */
        const val FORMAT = "2"
        /** Proton's web client keeps photos with a short side of 180 pixels. */
        const val PHOTO_SIDE = 180
        const val PHOTO_QUALITY = 90
        /** Far below the binder buffer: a slower phone took 480 KB badly. */
        const val BATCH_BYTES = 100_000
        const val BATCH_OPS = 100
    }

    private inline fun JSONArray.forEachObject(action: (JSONObject) -> Unit) {
        for (i in 0 until length()) optJSONObject(i)?.let(action)
    }

    private inline fun JSONArray.forEachString(action: (String) -> Unit) {
        for (i in 0 until length()) optString(i).takeIf { it.isNotEmpty() }?.let(action)
    }
}
