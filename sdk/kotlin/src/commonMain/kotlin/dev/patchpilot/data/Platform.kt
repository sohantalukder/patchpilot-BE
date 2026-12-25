package dev.patchpilot.data

// The platform layer: system crypto, files and clock. Nothing here is our own cryptography.

/** SHA-256 (MessageDigest; CommonCrypto on iOS). */
internal expect fun sha256(b: ByteArray): ByteArray

/** Whether spki (a P-256 SubjectPublicKeyInfo DER, already prefix-checked) is a point the platform accepts. */
internal expect fun p256KeyValid(spki: ByteArray): Boolean

/** ECDSA P-256/SHA-256 over message with a DER signature (SHA256withECDSA; SecKeyVerifySignature on iOS). */
internal expect fun p256Verify(spki: ByteArray, message: ByteArray, signature: ByteArray): Boolean

/** Whether s is in Unicode normalization form C. */
internal expect fun isNfc(s: String): Boolean

/** Bytes from the platform's secure random generator. */
internal expect fun randomBytes(n: Int): ByteArray

internal expect fun nowSeconds(): Long

/** Plain file operations on '/'-separated absolute paths. */
internal expect object Fs {
    /** The file's bytes, or null when it doesn't exist. */
    fun read(path: String): ByteArray?

    /** Writes and syncs a file in place. */
    fun write(path: String, data: ByteArray)

    fun mkdirs(path: String)

    /** Deletes a file or a directory tree; missing is fine. */
    fun delete(path: String)

    /** Names in a directory; empty when it doesn't exist. */
    fun list(dir: String): List<String>

    fun rename(from: String, to: String): Boolean
}

/** Writes a temp file, syncs it, then renames it over path, so readers see the old or the new bytes, never a mix. */
internal fun writeAtomic(path: String, data: ByteArray) {
    val tmp = "$path.tmp"
    Fs.write(tmp, data)
    if (!Fs.rename(tmp, path)) throw Fail("storage")
}
