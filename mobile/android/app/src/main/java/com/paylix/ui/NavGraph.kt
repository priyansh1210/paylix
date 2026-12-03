package com.paylix.ui

import androidx.compose.runtime.Composable
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.paylix.ui.auth.AuthScreen

@Composable
fun NavGraph() {
    val navController  = rememberNavController()
    val mainViewModel: MainViewModel = hiltViewModel()

    val startDestination = if (mainViewModel.isLoggedIn()) "main" else "auth"

    NavHost(navController = navController, startDestination = startDestination) {

        composable("auth") {
            AuthScreen(
                onSuccess = {
                    navController.navigate("main") {
                        popUpTo("auth") { inclusive = true }
                    }
                }
            )
        }

        composable("main") {
            MainScreen(
                onLogout = {
                    mainViewModel.logout()
                    navController.navigate("auth") {
                        popUpTo("main") { inclusive = true }
                    }
                }
            )
        }
    }
}
