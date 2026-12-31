package com.facebook.react.common

/** Stands in for React Native's class of the same name, which it throws to end the process after a fatal JavaScript error. */
class JavascriptException(message: String) : RuntimeException(message)
