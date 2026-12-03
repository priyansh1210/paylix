package com.paylix.ui

import androidx.lifecycle.ViewModel
import com.paylix.data.db.TokenStore
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject

@HiltViewModel
class MainViewModel @Inject constructor(
    private val tokenStore: TokenStore
) : ViewModel() {

    fun isLoggedIn(): Boolean = tokenStore.isLoggedIn()

    fun logout() = tokenStore.clearAll()
}
